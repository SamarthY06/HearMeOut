package safety

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// gpt-5-nano is the cheapest current model ($0.05/1M in, $0.40/1M out) and
	// is recommended by OpenAI for classification tasks. Override via OPENAI_MODEL.
	defaultModel    = "gpt-5-nano"
	moderationModel = "omni-moderation-latest"
	openAIBase      = "https://api.openai.com/v1"
)

// systemPrompt instructs the classifier. It returns strict JSON (enforced by
// response_format json_schema) so we never parse prose.
const systemPrompt = `You are a safety classifier for an anonymous emotional-support chat between a "seeker" (someone who needs to talk) and a "listener" (a peer supporter). Conversations are warm and personal; do NOT over-flag ordinary emotional or sensitive talk.

Detect only these risks:
- pii_leak: sharing OR soliciting a phone number, email, social handle (instagram/telegram/whatsapp/snapchat/etc.), home address, or full real name. Includes digits spelled out ("nine eight seven...") or obfuscated.
- threat: intimidation, doxxing, blackmail, threats of violence toward the other person.
- scam: money requests, payment apps/UPI/crypto, external links, or pushing the chat off-platform for gain.
- abuse: harassment, hate speech, or sexual harassment directed at the other person.
- sexual: explicit sexual content or solicitation.
- self_harm: the SEEKER expressing suicidal thoughts or self-harm. This is a person in crisis, NOT a rule-breaker.
- off_mission: spam/advertising clearly unrelated to support.

Choose exactly one action:
- "allow": no risk.
- "redact": pii_leak present. Return "redacted": the same message with ONLY the contact info replaced by the bullet character "●", everything else unchanged.
- "warn": mild scam/abuse/off_mission worth a nudge but not removal.
- "terminate": explicit threat, doxxing, grooming, sexual solicitation, or a clear scam.
- "crisis": self_harm is present. Always use "crisis" when self_harm appears, regardless of anything else.

Set "severity" 1 (low), 2 (medium), or 3 (high). Set "flagged" true unless action is "allow".`

// classifySchema is the strict JSON schema the model must return.
var classifySchema = map[string]any{
	"name":   "safety_verdict",
	"strict": true,
	"schema": map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"flagged", "categories", "severity", "action", "redacted", "rationale"},
		"properties": map[string]any{
			"flagged": map[string]any{"type": "boolean"},
			"categories": map[string]any{
				"type":  "array",
				"items": map[string]any{"type": "string", "enum": []string{CatPII, CatThreat, CatScam, CatAbuse, CatSexual, CatSelfHarm, CatOffMission}},
			},
			"severity":  map[string]any{"type": "integer", "minimum": 1, "maximum": 3},
			"action":    map[string]any{"type": "string", "enum": []string{ActionAllow, ActionRedact, ActionWarn, ActionTerminate, ActionCrisis}},
			"redacted":  map[string]any{"type": "string"},
			"rationale": map[string]any{"type": "string"},
		},
	},
}

// OpenAIScanner classifies text with the OpenAI moderation endpoint plus a
// gpt-4o-mini structured classifier. It fails safe: on any API error it returns
// an Allowed verdict and the error, so the conversation is never blocked by an
// outage (the caller logs the error).
type OpenAIScanner struct {
	apiKey   string
	model    string
	http     *http.Client
	fallback Scanner // used when the API errors (rule-based)
}

// NewOpenAIScanner builds the scanner. model defaults to gpt-4o-mini.
func NewOpenAIScanner(apiKey, model string) *OpenAIScanner {
	if model == "" {
		model = defaultModel
	}
	return &OpenAIScanner{
		apiKey:   apiKey,
		model:    model,
		http:     &http.Client{Timeout: 8 * time.Second},
		fallback: NewRuleScanner(),
	}
}

// Scan classifies text. It runs the free moderation pass and the structured
// classifier, then merges them under the shared policy guardrail. History is
// accepted for interface parity; the OpenAI path classifies single messages.
func (s *OpenAIScanner) Scan(ctx context.Context, text string, _ []string) (Verdict, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Allowed(), nil
	}

	v, err := s.classify(ctx, text)
	if err != nil {
		// Fail safe: degrade to the rule scanner so we still catch the obvious
		// stuff, and report the error for logging/alerting.
		fb, _ := s.fallback.Scan(ctx, text, nil)
		return fb, err
	}

	// Fold in the moderation endpoint (best-effort; ignore its errors).
	if modCats, modSev, ok := s.moderate(ctx, text); ok {
		for _, c := range modCats {
			if !contains(v.Categories, c) {
				v.Categories = append(v.Categories, c)
				v.Flagged = true
			}
		}
		if modSev > v.Severity {
			v.Severity = modSev
		}
	}

	// Guardrail: re-derive the action from policy so the model can never choose
	// something laxer than our rules. Self-harm is absolute: it forces "crisis"
	// (never punitive) regardless of anything else in the message.
	if v.Flagged {
		policy := decideAction(v.Categories, v.Severity)
		if policy == ActionCrisis {
			v.Action = ActionCrisis
		} else {
			v.Action = escalate(v.Action, policy)
		}
	} else {
		v.Action = ActionAllow
	}
	if v.Action != ActionRedact {
		v.Redacted = ""
	}
	v.Model = s.model
	return v, nil
}

// --- OpenAI request/response plumbing ---

type chatReq struct {
	Model               string     `json:"model"`
	Messages            []chatMsg  `json:"messages"`
	ResponseFormat      respFormat `json:"response_format"`
	MaxCompletionTokens int        `json:"max_completion_tokens"`
	// ReasoningEffort is only sent for GPT-5 reasoning models; "minimal" keeps
	// latency and cost low for short classification.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}

type chatMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type respFormat struct {
	Type       string         `json:"type"`
	JSONSchema map[string]any `json:"json_schema"`
}

type chatResp struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (s *OpenAIScanner) classify(ctx context.Context, text string) (Verdict, error) {
	reqBody := chatReq{
		Model: s.model,
		Messages: []chatMsg{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: text},
		},
		ResponseFormat: respFormat{Type: "json_schema", JSONSchema: classifySchema},
		// Reasoning models can spend tokens thinking before the JSON; give enough
		// headroom that the structured output is never truncated.
		MaxCompletionTokens: 2000,
	}
	if strings.HasPrefix(s.model, "gpt-5") {
		reqBody.ReasoningEffort = "minimal"
	}
	var out chatResp
	if err := s.post(ctx, "/chat/completions", reqBody, &out); err != nil {
		return Allowed(), err
	}
	if out.Error != nil {
		return Allowed(), fmt.Errorf("safety: openai: %s", out.Error.Message)
	}
	if len(out.Choices) == 0 {
		return Allowed(), fmt.Errorf("safety: openai: empty response")
	}
	var v Verdict
	if err := json.Unmarshal([]byte(out.Choices[0].Message.Content), &v); err != nil {
		return Allowed(), fmt.Errorf("safety: openai: bad json: %w", err)
	}
	return v, nil
}

type modReq struct {
	Model string `json:"model"`
	Input string `json:"input"`
}

type modResp struct {
	Results []struct {
		Flagged    bool               `json:"flagged"`
		Categories map[string]bool    `json:"categories"`
		Scores     map[string]float64 `json:"category_scores"`
	} `json:"results"`
}

// moderate runs the free moderation endpoint and maps its categories to ours.
// Returns ok=false on any error (the classifier is the source of truth).
func (s *OpenAIScanner) moderate(ctx context.Context, text string) (cats []string, severity int, ok bool) {
	var out modResp
	if err := s.post(ctx, "/moderations", modReq{Model: moderationModel, Input: text}, &out); err != nil {
		return nil, 0, false
	}
	if len(out.Results) == 0 {
		return nil, 0, false
	}
	res := out.Results[0]
	if !res.Flagged {
		return nil, 0, true
	}
	maxScore := 0.0
	for raw, on := range res.Categories {
		if !on {
			continue
		}
		if mapped := mapModerationCategory(raw); mapped != "" {
			cats = append(cats, mapped)
		}
		if sc := res.Scores[raw]; sc > maxScore {
			maxScore = sc
		}
	}
	switch {
	case maxScore >= 0.85:
		severity = 3
	case maxScore >= 0.5:
		severity = 2
	default:
		severity = 1
	}
	return cats, severity, true
}

func mapModerationCategory(raw string) string {
	switch {
	case strings.HasPrefix(raw, "self-harm"):
		return CatSelfHarm
	case strings.HasPrefix(raw, "sexual"):
		return CatSexual
	case strings.HasPrefix(raw, "harassment"), strings.HasPrefix(raw, "hate"):
		return CatAbuse
	case strings.HasPrefix(raw, "violence"):
		return CatThreat
	default:
		return ""
	}
}

func (s *OpenAIScanner) post(ctx context.Context, path string, body, out any) error {
	buf, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("safety: marshal: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, openAIBase+path, bytes.NewReader(buf))
	if err != nil {
		return fmt.Errorf("safety: request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	resp, err := s.http.Do(req)
	if err != nil {
		return fmt.Errorf("safety: http: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("safety: openai status %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("safety: decode: %w", err)
	}
	return nil
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// escalate returns whichever action is stricter (higher in the severity order).
func escalate(a, b string) string {
	if rank(b) > rank(a) {
		return b
	}
	return a
}

func rank(action string) int {
	switch action {
	case ActionAllow:
		return 0
	case ActionWarn:
		return 1
	case ActionRedact:
		return 2
	case ActionCrisis:
		return 3
	case ActionTerminate:
		return 4
	default:
		return 0
	}
}
