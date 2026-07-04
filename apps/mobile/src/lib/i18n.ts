import { useEffect, useState } from 'react';
import { NativeModules, Platform } from 'react-native';

// Lightweight, dependency-free i18n (English + Hindi). Avoids a native locale
// module (no rebuild needed). Strings live in flat dictionaries; t() falls back
// en -> key so a missing translation is never a crash, just untranslated.

export type Lang = 'en' | 'hi';

type Dict = Record<string, string>;

const en: Dict = {
  // common
  'common.cancel': 'Cancel',
  'common.continue': 'Continue',
  'common.end': 'End',
  'common.later': 'Later',
  'common.loading': 'Loading…',
  'common.logout': 'Log out',
  'common.retry': 'Try again',
  // home
  'home.seekerTab': 'Hear me, please.',
  'home.listenerTab': "I'm listening.",
  'home.feeling': 'How are you feeling?',
  'home.lead': "Tell us a little, and we'll find you a kind listener - anonymously.",
  'home.quickChat': 'Quick match - chat',
  'home.quickCall': 'Quick match - call',
  'home.browse': 'Browse listeners',
  'home.yourPeople': 'Your people',
  'home.wallet': 'Wallet',
  'home.preferences': 'Preferences',
  'home.available': 'You are available',
  'home.offline': 'You are offline',
  // intake
  'intake.who': 'Who would you like to talk to?',
  'intake.mind': "What's on your mind?",
  'intake.note': 'Anything they should know? (optional)',
  'intake.find': 'Find a listener',
  'intake.anyone': 'Anyone',
  'intake.woman': 'A woman',
  'intake.man': 'A man',
  'intake.nonbinary': 'Non-binary',
  'intake.notePlaceholder': 'e.g. just had a rough day and need to vent',
  // no match / AI
  'match.noneTitle': 'No one is free right now',
  'match.noneBody': 'Please try again in a little while.',
  'match.aiOffer': 'Would you like to talk to our AI companion in the meantime?',
  'match.talkToAI': 'Talk to AI',
  'ai.disclosure': "You're talking to an AI companion, not a human.",
  'ai.title': 'AI companion',
  'ai.sub': "Here to listen. Switch to a human when one's free.",
  'ai.findHuman': 'Find a human listener',
  // report
  'report.title': 'Report this person',
  'report.lead': "You're anonymous. This won't be shown to them.",
  'report.alsoBlock': "Also block them (you won't be matched again)",
  'report.submit': 'Submit report',
  'report.thanks': 'Thanks — our team will review this.',
  // schedule
  'schedule.title': 'Talk later with {name}',
  'schedule.lead': "Propose a time. They'll confirm, and you'll both get a reminder.",
  'schedule.when': 'When',
  'schedule.how': 'How',
  'schedule.propose': 'Propose time',
};

const hi: Dict = {
  'common.cancel': 'रद्द करें',
  'common.continue': 'जारी रखें',
  'common.end': 'समाप्त करें',
  'common.later': 'बाद में',
  'common.loading': 'लोड हो रहा है…',
  'common.logout': 'लॉग आउट',
  'common.retry': 'फिर से कोशिश करें',
  'home.seekerTab': 'मेरी सुनिए।',
  'home.listenerTab': 'मैं सुन रहा/रही हूँ।',
  'home.feeling': 'आप कैसा महसूस कर रहे हैं?',
  'home.lead': 'थोड़ा बताइए, और हम आपके लिए एक दयालु श्रोता ढूँढेंगे - गुमनाम रूप से।',
  'home.quickChat': 'तुरंत मैच - चैट',
  'home.quickCall': 'तुरंत मैच - कॉल',
  'home.browse': 'श्रोता देखें',
  'home.yourPeople': 'आपके लोग',
  'home.wallet': 'वॉलेट',
  'home.preferences': 'प्राथमिकताएँ',
  'home.available': 'आप उपलब्ध हैं',
  'home.offline': 'आप ऑफ़लाइन हैं',
  'intake.who': 'आप किससे बात करना चाहेंगे?',
  'intake.mind': 'आपके मन में क्या है?',
  'intake.note': 'कुछ और जो उन्हें जानना चाहिए? (वैकल्पिक)',
  'intake.find': 'श्रोता ढूँढें',
  'intake.anyone': 'कोई भी',
  'intake.woman': 'एक महिला',
  'intake.man': 'एक पुरुष',
  'intake.nonbinary': 'नॉन-बाइनरी',
  'intake.notePlaceholder': 'जैसे: दिन कठिन रहा और मन हल्का करना है',
  'match.noneTitle': 'अभी कोई उपलब्ध नहीं है',
  'match.noneBody': 'कृपया थोड़ी देर बाद फिर कोशिश करें।',
  'match.aiOffer': 'क्या आप इस बीच हमारे AI साथी से बात करना चाहेंगे?',
  'match.talkToAI': 'AI से बात करें',
  'ai.disclosure': 'आप एक AI साथी से बात कर रहे हैं, किसी इंसान से नहीं।',
  'ai.title': 'AI साथी',
  'ai.sub': 'सुनने के लिए यहाँ। जब कोई इंसान उपलब्ध हो तो बदल सकते हैं।',
  'ai.findHuman': 'एक इंसान श्रोता ढूँढें',
  'report.title': 'इस व्यक्ति की रिपोर्ट करें',
  'report.lead': 'आप गुमनाम हैं। यह उन्हें नहीं दिखाया जाएगा।',
  'report.alsoBlock': 'उन्हें ब्लॉक भी करें (दोबारा मैच नहीं होंगे)',
  'report.submit': 'रिपोर्ट भेजें',
  'report.thanks': 'धन्यवाद — हमारी टीम इसकी समीक्षा करेगी।',
  'schedule.title': '{name} के साथ बाद में बात करें',
  'schedule.lead': 'एक समय प्रस्तावित करें। वे पुष्टि करेंगे, और आप दोनों को याद दिलाया जाएगा।',
  'schedule.when': 'कब',
  'schedule.how': 'कैसे',
  'schedule.propose': 'समय प्रस्तावित करें',
};

const dicts: Record<Lang, Dict> = { en, hi };

// Best-effort device language WITHOUT a native locale dependency.
function detectLang(): Lang {
  try {
    const raw =
      Platform.OS === 'ios'
        ? NativeModules.SettingsManager?.settings?.AppleLocale ||
          NativeModules.SettingsManager?.settings?.AppleLanguages?.[0]
        : NativeModules.I18nManager?.localeIdentifier;
    if (typeof raw === 'string' && raw.toLowerCase().startsWith('hi')) return 'hi';
  } catch {
    /* fall through to default */
  }
  return 'en';
}

let current: Lang = detectLang();
const listeners = new Set<() => void>();

export function getLang(): Lang {
  return current;
}

export function setLang(lang: Lang): void {
  current = lang;
  listeners.forEach((l) => l());
}

// Subscribe to language changes (for a hook that re-renders on switch).
export function onLangChange(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

// t looks up a key in the current language, falling back to English then the key
// itself. Supports {placeholder} interpolation.
export function t(key: string, vars?: Record<string, string | number>): string {
  let s = dicts[current][key] ?? dicts.en[key] ?? key;
  if (vars) {
    for (const [k, v] of Object.entries(vars)) {
      s = s.replace(new RegExp(`\\{${k}\\}`, 'g'), String(v));
    }
  }
  return s;
}

// useT returns a t() bound to the current language and re-renders the component
// when the language changes.
export function useT(): { t: typeof t; lang: Lang; setLang: (l: Lang) => void } {
  const [, force] = useState(0);
  useEffect(() => onLangChange(() => force((n) => n + 1)), []);
  return { t, lang: current, setLang };
}
