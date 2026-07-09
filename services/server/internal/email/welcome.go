package email

import (
	"fmt"
	"html"
	"strings"
)

// Welcome builds the one-time welcome email (subject, HTML, plain text) for a
// newly created account. name is the member's chosen alias; a friendly greeting
// falls back gracefully when it is empty. No links or codes: this is a warm
// hello, not a verification step (the address is already provider-verified).
func Welcome(name string) (subject, htmlBody, textBody string) {
	greetingName := strings.TrimSpace(name)
	if greetingName == "" {
		greetingName = "there"
	}
	safeName := html.EscapeString(greetingName)

	subject = "Welcome to HearMeOut"

	textBody = fmt.Sprintf(`Hi %s,

Welcome to HearMeOut, a calm, anonymous space to be heard.

Whenever something is on your mind, open the app and get matched with a
caring listener in seconds, by chat or voice. An AI companion is there for
the moments no one else is free.

You stay anonymous the whole way through.

Take care,
The HearMeOut team`, greetingName)

	htmlBody = fmt.Sprintf(`<!doctype html>
<html>
  <body style="margin:0;background:#0A0F24;font-family:-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#E8ECF6;">
    <div style="max-width:520px;margin:0 auto;padding:40px 28px;">
      <h1 style="font-size:22px;margin:0 0 16px;color:#ffffff;">Welcome to HearMeOut, %s</h1>
      <p style="font-size:15px;line-height:24px;color:#B9C2DA;margin:0 0 16px;">
        A calm, anonymous space to be heard. Whenever something is on your mind,
        open the app and get matched with a caring listener in seconds, by chat
        or voice.
      </p>
      <p style="font-size:15px;line-height:24px;color:#B9C2DA;margin:0 0 16px;">
        An AI companion is there for the moments no one else is free, and you
        stay anonymous the whole way through.
      </p>
      <p style="font-size:15px;line-height:24px;color:#B9C2DA;margin:24px 0 0;">
        Take care,<br/>The HearMeOut team
      </p>
    </div>
  </body>
</html>`, safeName)

	return subject, htmlBody, textBody
}
