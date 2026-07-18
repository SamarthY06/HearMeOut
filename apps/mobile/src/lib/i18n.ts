import { useEffect, useState } from "react";
import { NativeModules, Platform } from "react-native";
import * as storage from "./storage";

const LANG_KEY = "hmo.lang";

// Lightweight, dependency-free i18n (English + Hindi). Avoids a native locale
// module (no rebuild needed). Strings live in flat dictionaries; t() falls back
// en -> key so a missing translation is never a crash, just untranslated.

export type Lang = "en" | "hi";

type Dict = Record<string, string>;

const en: Dict = {
  // ---- common ----
  "common.cancel": "Cancel",
  "common.continue": "Continue",
  "common.back": "Back",
  "common.finish": "Finish",
  "common.error": "Something went wrong",
  "common.tryAgain": "Please try again.",
  "common.save": "Save",
  "common.close": "Close",
  "common.end": "End",
  "common.later": "Later",
  "common.loading": "Loading…",
  "common.logout": "Log out",
  "common.retry": "Try again",
  "common.send": "Send",
  "common.skip": "Skip",
  "common.submit": "Submit",
  "common.anonymous": "Anonymous",
  "common.you": "You",
  "common.upload": "Upload",
  "common.online": "Online",
  "common.offline": "Offline",
  "common.ok": "OK",
  "common.notNow": "Not now",

  // ---- sign-in ----
  "auth.title": "Hear Me Out",
  "auth.subtitle":
    "A safe, anonymous space to talk, or to listen. Sign in to begin, your name and details are never shown to anyone.",
  "auth.google": "Continue with Google",
  "auth.apple": "Continue with Apple",
  "auth.testSignIn": "Test build sign-in",
  "auth.email": "Email",
  "auth.emailPlaceholder": "tester@example.com",
  "auth.testContinue": "Continue (test)",
  "auth.failTitle": "Could not sign in",
  "auth.enterEmail": "Enter a test email",
  "auth.tryAgain": "Please try again.",
  "auth.googleUnconfigured":
    "Google sign-in isn't set up for this build yet. Please use the test sign-in below.",

  // ---- onboarding wizard ----
  "ob.look": "Pick your look",
  "ob.lookLead":
    "Choose a character, or upload your own. No real photo needed, it's how others see you.",
  "ob.displayName": "Display name",
  "ob.gender": "How do you identify?",
  "ob.genderLead":
    "This helps people find someone they feel comfortable with. You can choose not to say.",
  "ob.languages": "Languages",
  "ob.languagesLead": "Which languages are you comfortable talking in?",
  "ob.mind": "What's on your mind?",
  "ob.mindLead":
    "Pick anything that fits. We use this to connect you with the right person. Optional.",
  "ob.about": "Tell people about you",
  "ob.aboutLead":
    "A few warm words help others feel at ease. This one is required, never share details that identify you.",
  "ob.aboutMe": "About me",
  "ob.aboutPlaceholder": "I'm a calm listener who loves quiet mornings…",
  "ob.answerPlaceholder": "Your answer (optional)",
  "ob.phone": "Your phone number",
  "ob.phoneLead":
    "We use it only to keep the space genuine and to reach you about your account. It stays private, never shown to other members. You stay anonymous.",
  "ob.phoneLabel": "Phone number",
  "ob.phonePlaceholder": "+91 98xxxxxxxx",
  "ob.photosNeeded": "Photos needed",
  "ob.photosNeededBody": "Allow photo access to upload an avatar.",
  "ob.checkNumber": "Check your number",
  "ob.checkNumberBody": "Enter a valid phone number",
  "ob.couldNotFinish": "Could not finish",

  // ---- home ----
  "home.you": "You are",
  "home.seekerTab": "Talk",
  "home.listenerTab": "Listen",
  "home.feeling": "How are you feeling?",
  "home.lead":
    "Tell us a little, and we'll find you a kind listener, anonymously.",
  "home.quickChat": "Quick chat",
  "home.quickCall": "Quick call",
  "home.browse": "Browse listeners",
  "home.yourPeople": "Your people",
  "home.wallet": "Wallet",
  "home.preferences": "Preferences",
  "home.earnings": "Earnings",
  "home.available": "You are available",
  "home.offline": "You are offline",
  "home.logoutTitle": "Log out?",
  "home.logoutBody": "You can sign back in anytime.",
  "home.couldNotStart": "Could not start",
  "home.timeToTalk": "Time to talk",
  "home.scheduledReady": "Your scheduled session is ready.",
  "home.notOnlineYet": "They are not online yet",
  "home.notOnlineYetBody": "Try again in a moment.",
  "home.scheduledSession": "Scheduled session",
  "home.scheduledSessionBody":
    "Someone you scheduled with is ready. Go online to connect.",
  "home.notifications": "Notifications",

  // ---- bottom tabs ----
  "tabs.home": "Home",
  "tabs.discover": "Discover",
  "tabs.people": "People",

  // ---- become a listener ----
  "listener.become": "Become a listener",
  "listener.setupLead":
    "Listeners are verified so the space stays genuine and safe. Add a short bio, your social profile, and a quick selfie video. You stay anonymous to seekers, verification is private.",
  "listener.bio": "Short bio",
  "listener.bioPlaceholder": "I'm here to listen, no judgment.",
  "listener.social": "Social profile (Instagram / LinkedIn link or @handle)",
  "listener.socialPlaceholder": "@yourhandle or profile link",
  "listener.recordVideo": "Record a 5-second verification video",
  "listener.videoRecorded": "Video recorded, re-record",
  "listener.apply": "Apply to listen",
  "listener.cameraNeeded": "Camera needed",
  "listener.cameraBody": "Allow camera access to record your verification video.",
  "listener.videoTooLarge": "Video too large",
  "listener.videoTooLargeBody": "Please record a shorter clip (a few seconds).",
  "listener.couldNotRecord": "Could not record",
  "listener.almostThere": "Almost there",
  "listener.almostThereBody":
    "Add your social profile and record the short verification video.",
  "listener.submitted": "Submitted for review",
  "listener.submittedBody":
    "Thanks! Our team verifies listeners to keep people safe. You'll be able to go online once you're approved.",
  "listener.couldNotSubmit": "Could not submit",
  "listener.underReview": "Verification under review",
  "listener.pendingTitle": "Verification in review",
  "listener.pendingBody":
    "We're reviewing your video to keep people safe. You can't go online yet, we'll verify you soon. Recorded the wrong clip? You can send a new one.",
  "listener.rejectedTitle": "Not approved yet",
  "listener.rejectedBody":
    "Your last verification wasn't approved. Record a new video and we'll take another look.",
  "listener.resubmit": "Record a new video",
  "listener.resubmitTitle": "Resubmit verification",
  "listener.resubmitLead": "Record a fresh liveness video and confirm your handle.",
  "listener.verifyToGoOnline": "Verify to go online",
  "listener.couldNotUpdate": "Could not update",
  "listener.availStayNearby": "Stay nearby, we'll send you someone who needs to talk.",
  "listener.availCalmMoment": "Go online when you have a calm moment to listen.",
  "listener.someoneWantsTalk": "Someone would like to talk",
  "listener.accept": "Accept",
  "listener.pass": "Pass",
  "listener.justMissed": "Just missed it",
  "listener.justMissedBody": "That request was taken or expired.",
  "listener.couldNotAccept": "Could not accept",

  // ---- liveness recorder (full-screen camera) ----
  "liveness.title": "Verification video",
  "liveness.hold": "Hold still and look at the camera",
  "liveness.tapToRecord": "Tap to record 5 seconds",
  "liveness.recording": "Recording...",
  "liveness.denied":
    "Camera access is off. Turn it on in Settings to record your verification video.",
  "liveness.allow": "Allow camera",

  // ---- incoming offer card ----
  "offer.wants": "{name} wants a {mode} about {topics}.",
  "offer.something": "something on their mind",
  "offer.modeCall": "call",
  "offer.modeChat": "chat",

  // ---- intake sheet ----
  "intake.who": "Who would you like to talk to?",
  "intake.mind": "What's on your mind?",
  "intake.note": "Anything they should know? (optional)",
  "intake.find": "Find a listener",
  "intake.anyone": "Anyone",
  "intake.woman": "A woman",
  "intake.man": "A man",
  "intake.nonbinary": "Non-binary",
  "intake.notePlaceholder": "e.g. just had a rough day and need to vent",

  // ---- browse ----
  "browse.title": "Browse listeners",
  "browse.gender": "Gender",
  "browse.language": "Language",
  "browse.topic": "Topic",
  "browse.any": "Any",
  "browse.anyLanguage": "Any language",
  "browse.finding": "Finding listeners…",
  "browse.none": "No one matches these filters right now. Try widening them.",

  // ---- profile ----
  "profile.title": "Profile",
  "profile.loading": "Loading profile…",
  "profile.unavailable": "This listener is no longer available.",
  "profile.activeNow": "Active now",
  "profile.about": "About",
  "profile.asListener": "As a listener",
  "profile.comfortableWith": "Comfortable with",
  "profile.speaks": "Speaks",
  "profile.noteLabel": "What's on your mind? (optional)",
  "profile.notePlaceholder": "A few words help them understand",
  "profile.hearMe": "Hear me, please.",
  "profile.call": "Call",
  "profile.gotBusy": "{name} just got busy",
  "profile.gotBusyBody": "They are talking to someone else right now. Try another listener.",
  "profile.couldNotConnect": "Could not connect",
  "profile.verified": "Verified",
  "profile.appearance": "Appearance",
  "profile.editProfile": "Edit profile",
  "profile.helpSafety": "Help & safety",

  // ---- session (chat + call) ----
  "session.talkingWith": "Talking with",
  "session.call": "Call",
  "session.typeMessage": "Type a message",
  "session.sayHello": "Say hello when you're ready. This chat is private and disappears after.",
  "session.report": "Report",
  "session.tapDismiss": "Tap to dismiss",
  "session.onCall": "On call",
  "session.connected": "Connected",
  "session.reconnecting": "Reconnecting…",
  "session.callEnded": "Call ended",
  "session.callChipStarted": "Call started",
  "session.callChipEnded": "Call ended",
  "session.connecting": "Connecting…",
  "session.mute": "Mute",
  "session.unmute": "Unmute",
  "session.howFeel": "How did that feel?",
  "session.feedbackLead": "Your feedback helps us find better listeners for everyone.",
  "session.helped": "It helped",
  "session.notReally": "Not really",
  "session.talkAgain": "I'd talk to {name} again",
  "session.wasEnded": "This conversation was ended",
  "session.ended": "Conversation ended",
  "session.backHome": "Back to home",
  "session.noResponse": "Listener didn't respond",
  "session.noResponseBody": "You haven't been charged, let's find someone else.",
  "session.callFailed": "Call could not connect",
  "session.micOffTitle": "Microphone is off",
  "session.micOffBody": "We could not turn on your mic, so you are muted for now. You can still hear the other person. Tap Allow microphone to try again.",
  "session.micAllow": "Allow microphone",
  "session.micJustListen": "Continue and just listen",
  "session.micOpenSettings": "Open Settings",
  "session.msgNotSent": "Message not sent",
  "session.closedTitle": "This conversation is closed",
  "session.closedBody":
    "You can no longer send messages in this chat. It was ended, or you can no longer reach each other.",
  "session.callStartFail": "Could not start the call",
  "session.endedFlaggedBody":
    "Our safety system flagged a message that breaks our community guidelines. This conversation has been logged and will be reviewed.",
  "session.endedSafetyBody":
    "This conversation was ended for a safety reason. You did nothing wrong - we end chats automatically when something looks unsafe.",
  "session.seekerNote": "{peer} can start a voice call when you're ready.",
  "session.grantCall": "Let {peer} call you anytime",
  "session.inviteTitle": "{peer} invited you to a voice call",
  "session.inviteBody": "Only your listener can start this. Join when you're ready.",
  "session.joinCall": "Join call",
  "session.stayChat": "Stay on chat",
  "session.callEndedBody":
    "You talked for {count} {unit}. Take a breath, you're doing okay.",
  "session.minute": "minute",
  "session.minutes": "minutes",
  "session.notePlaceholder": "Add a thank-you note (optional)…",
  "session.greeting":
    "You are connected. This is a safe space, share whatever is on your mind whenever you are ready.",
  "session.loadFailed": "We couldn't load your messages. Tap to try again.",
  "session.callChipDeclined": "Call declined, staying on chat",
  "session.exitTitle": "Leave this chat?",
  "session.exitBody": "Your conversation stays here, you can come back and message anytime.",
  "session.exitStay": "Stay",
  "session.exitConfirm": "Exit",
  "session.presenceOnline": "Online",
  "session.presenceOffline": "Offline",
  "session.presenceBusy": "On a call",
  "session.lastSeen": "Last seen {when}",
  "session.lastSeenJustNow": "just now",
  "session.lastSeenMin": "{n}m ago",
  "session.lastSeenHour": "{n}h ago",
  "session.lastSeenDay": "{n}d ago",

  // ---- report sheet ----
  "report.title": "Report this person",
  "report.lead": "You're anonymous. This won't be shown to them.",
  "report.alsoBlock": "Also block them (you won't be matched again)",
  "report.submit": "Submit report",
  "report.thanks": "Thanks — our team will review this.",
  "report.reasonHarassment": "Harassment",
  "report.reasonInappropriate": "Inappropriate / sexual",
  "report.reasonUncomfortable": "Made me uncomfortable",
  "report.reasonSpam": "Spam / ads",
  "report.reasonMoney": "Asked for money / contact",
  "report.reasonSafety": "Safety concern",
  "report.reasonOther": "Other",
  "report.detailsPlaceholder": "Anything else we should know? (optional)",
  "report.pickReason": "Pick a reason",
  "report.pickReasonBody": "Let us know what happened.",
  "report.thanksTitle": "Thank you",
  "report.thanksBody": "Our team will review this.",
  "report.couldNotReport": "Could not report",

  // ---- schedule sheet ----
  "schedule.title": "Talk later with {name}",
  "schedule.lead":
    "Propose a time. They'll confirm, and you'll both get a reminder.",
  "schedule.when": "When",
  "schedule.how": "How",
  "schedule.propose": "Propose time",
  "schedule.chat": "Chat",
  "schedule.call": "Call",
  "schedule.pickTime": "Pick a time",
  "schedule.pickTimeBody": "When would you like to talk?",
  "schedule.proposed": "Proposed",
  "schedule.proposedBody": "We'll let {name} know. You'll both get a reminder.",
  "schedule.couldNotPropose": "Could not propose",

  // ---- match / searching ----
  "match.noneTitle": "No one is free right now",
  "match.noneBody": "Please try again in a little while.",
  "match.aiOffer":
    "Would you like to talk to our AI companion in the meantime?",
  "match.talkToAI": "Talk to AI",
  "search.finding": "Finding someone for you",
  "search.findingLead":
    "We're reaching out to a kind listener for a {mode}. Take a breath, this usually only takes a moment.",
  "search.chat": "chat",
  "search.callWord": "call",
  "search.failedLead":
    "Everyone available is in a conversation right now. Please try again in a little while.",
  "search.backHome": "Back home",
  "search.filteredEmptyTitle": "No matching listeners right now",
  "search.filteredEmptyBody":
    "No listeners matching your preference are free right now. Would you like to try anyone?",
  "search.tryAnyone": "Try anyone",

  // ---- AI companion ----
  "ai.meet": "Meet your companion",
  "ai.meetLead": "An AI who listens any time, and remembers your past talks.",
  "ai.bestFor": "Best for",
  "ai.feelsLike": "Feels like",
  "ai.startWith": "Start talking with {name}",
  "ai.disclosure": "You're talking to an AI companion, not a human.",
  "ai.title": "AI companion",
  "ai.sub": "Here to listen. Switch to a human when one's free.",
  "ai.findHuman": "Find a human listener",
  "ai.connecting": "Connecting…",
  "ai.ended": "Ended",
  "ai.time": "Time",
  "ai.spent": "Spent",
  "ai.min": "{n} min",
  "ai.topUp": "Top up to talk",
  "ai.topUpBody": "Add a little credit to talk with the AI companion.",
  "ai.notAvailable": "Not available",
  "ai.notAvailableBody": "The AI companion is unavailable right now.",
  "ai.couldNotStart": "Could not start",
  "ai.lowBalance": "Low balance",
  "ai.lowBalanceBody": "You're low on credit, top up to keep talking.",
  "ai.sessionEnded": "Session ended",
  "ai.outOfCredit": "Out of credit. Top up to talk again.",

  // ---- wallet ----
  "wallet.title": "Wallet",
  "wallet.balance": "Balance",
  "wallet.note":
    "Add a little whenever you're ready. Each 30-minute session is ₹50, it goes straight to your listener.",
  "wallet.addMoney": "Add money",
  "wallet.add": "Add ₹{amount}",
  "wallet.razorpay": "Secure UPI / card payment via Razorpay.",
  "wallet.couldNotAdd": "Could not add money",

  // ---- connections ----
  "conn.title": "Your people",
  "conn.lead": "Listeners you've talked with before.",
  "conn.none": "No connections yet. They'll appear here after your first talk.",
  "conn.talk": "talk",
  "conn.talks": "talks",
  "conn.reconnect": "Reconnect",
  "conn.talkLater": "Talk later",
  "conn.unavailable": "{name} isn't available",
  "conn.unavailableBody": "They may be offline right now.",
  "conn.companions": "Your companions",

  // ---- exit (Android back-to-exit confirmation) ----
  "exit.title": "Leave HearMeOut?",
  "exit.body": "Do you want to exit the app?",
  "exit.stay": "Stay",
  "exit.confirm": "Exit",

  // ---- crisis ----
  "crisis.title": "You're not alone",
  "crisis.lead":
    "It sounds like you're going through something really painful. Talking to a trained counsellor can help right now, and it's free and confidential.",
  "crisis.emergency":
    "If you are in immediate danger, call your local emergency number.",
  "crisis.back": "Back to safety",

  // ---- earnings ----
  "earn.title": "Earnings",
  "earn.lifetime": "Lifetime earned",
  "earn.available": "Available to withdraw: {amount}",
  "earn.sessions": "Sessions",
  "earn.rating": "Rating",
  "earn.missed": "Missed",
  "earn.whereePaid": "Where you get paid",
  "earn.upiId": "UPI ID",
  "earn.changeUpi": "Change UPI",
  "earn.howOften": "How often?",
  "earn.weekly": "Weekly (free)",
  "earn.instant": "Instant",
  "earn.withdrawNow": "Withdraw now",
  "earn.yourUpi": "Your UPI ID",
  "earn.upiPlaceholder": "name@bank",
  "earn.saveUpi": "Save UPI",
  "earn.couldNotSave": "Could not save",
  "earn.withdrawStarted": "Withdrawal started",
  "earn.couldNotWithdraw": "Could not withdraw",
  "earn.devNote":
    "Each ₹50 a seeker pays lands in your wallet when the call ends. Choose how it reaches your bank below.",
  "earn.weeklyDisclaimer":
    "Weekly payouts are free, we batch everyone together once a week, so there’s no transfer fee.",
  "earn.instantDisclaimer":
    "Instant transfers reach you right away but may carry a small payout fee. Weekly is free.",
  "earn.minNote":
    "You can withdraw once you’ve earned ₹100. Or leave it on weekly, it pays out automatically.",
  "earn.needUpiNote": "Save your UPI ID above to cash out to your bank.",
  "earn.invalidUpi": "Enter a valid UPI like name@bank",
  "earn.withdrawConfirmTitle": "Cash out to UPI?",
  "earn.withdrawConfirmBody": "We’ll send {amount} to {upi}. This can’t be undone.",
  "earn.withdrawConfirmCta": "Cash out {amount}",
  "earn.withdrawOnWay": "{amount} is on its way to your UPI ({status}).",

  // ---- preferences ----
  "pref.title": "Your profile",
  "pref.lead":
    "We use these to match you with the right person. Nothing here identifies you.",
  "pref.displayName": "Display name (pseudonym)",
  "pref.gender": "Gender",
  "pref.languages": "Languages",
  "pref.mind": "What's on your mind?",
  "pref.about": "About me",
  "pref.aboutPlaceholder": "A few warm words about you",
  "pref.starters": "Conversation starters",
  "pref.answerPlaceholder": "Your answer (optional)",
  "pref.language": "Language / भाषा",
  "pref.dangerZone": "Danger zone",
  "pref.deleteAccount": "Delete my account",
  "pref.deleting": "Deleting…",
  "pref.enterName": "Please enter a display name",
  "pref.couldNotSave": "Could not save",
  "pref.deleteTitle": "Delete your account",
  "pref.deleteBody":
    "This permanently removes your profile, connections, and history. This cannot be undone.",
  "pref.deleteSure": "Are you absolutely sure?",
  "pref.deleteConfirm": "Type DELETE to confirm this can't be undone.",
  "pref.couldNotDelete": "Could not delete account",
  "pref.noGoBack": "No, go back",
  "pref.yesDelete": "Yes, permanently delete",

  // ---- waitlist ----
  "wait.inTitle": "You're in",
  "wait.inLead": "Thanks for waiting. You can start a session now.",
  "wait.enter": "Enter Hear Me Out",
  "wait.onList": "You're on the waitlist",
  "wait.onListLead":
    "We open seats in small batches to keep the space calm and safe. We'll let you know the moment it's your turn.",
  "wait.skipLine": "Skip the line, become a listener",

  // ---- pending / verification ----
  "pending.verifying": "Verifying you",
  "pending.needsTry": "Verification needs another try",
  "pending.verifyingLead":
    "Thanks for your selfie. Our team is reviewing it, this usually takes a little while.",
  "pending.rejectedLead":
    "We couldn't confirm your selfie. Please retake it in good light, with your face clearly visible.",
  "pending.checkStatus": "Check status",
  "pending.checking": "Checking…",
  "pending.resubmit": "Resubmit selfie",
  "pending.retake": "Retake selfie",
  "pending.cameraNeeded": "Camera needed",
  "pending.cameraBody": "Allow camera access to retake your verification selfie.",
  "pending.couldNotResubmit": "Could not resubmit",

  // ---- option labels (values stay English for matching; labels localize) ----
  "gender.female": "Woman",
  "gender.male": "Man",
  "gender.nonbinary": "Non-binary",
  "gender.undisclosed": "Prefer not to say",
  "gender.unspecified": "Not specified",
  "topic.Stress": "Stress",
  "topic.Anxiety": "Anxiety",
  "topic.Relationships": "Relationships",
  "topic.Work": "Work",
  "topic.Family": "Family",
  "topic.Loneliness": "Loneliness",
  "topic.Studies": "Studies",
  "topic.Grief": "Grief",
  "lang.English": "English",
  "lang.Hindi": "Hindi",
  "lang.Punjabi": "Punjabi",
  "lang.Bengali": "Bengali",
  "lang.Tamil": "Tamil",
  "lang.Telugu": "Telugu",
  "lang.Marathi": "Marathi",
  "prompt.0": "A good day for me is",
  "prompt.1": "Something that calms me down",
  "prompt.2": "I feel most understood when",
  "prompt.3": "Lately I've been thinking about",
  "prompt.4": "You can talk to me about",
  "prompt.5": "A small thing that made me smile",

  // ---- onboarding: welcome + how it works (redesign) ----
  "ob.welcomeTagline": "You don't have to hold it alone.",
  "ob.getStarted": "Get started",
  "ob.howEyebrow": "How it works",
  "ob.howTitle": "Someone's always here.",
  "ob.howRealTitle": "Real people who get it",
  "ob.howRealBody": "Kind, verified listeners.",
  "ob.howCompanionTitle": "Or a companion, instantly",
  "ob.howCompanionBody": "Ava or Arjun when no one's free.",
  "ob.howAnonTitle": "Anonymous, always",
  "ob.howAnonBody": "Just a name you pick.",
  "ob.createAccount": "Create your account",
  "ob.authFootnote": "Google everywhere. Apple on iPhone.",

  // ---- onboarding: choose your path ----
  "path.title": "What brings you here?",
  "path.lead":
    "You can switch anytime later from the Talk / Listen toggle. This just sets where we start you.",
  "path.seeker": "I need to talk",
  "path.seekerSub": "Find a kind listener or a companion.",
  "path.listener": "I want to be there for others",
  "path.listenerSub": "Verify and become a listener.",

  // ---- onboarding: choose your colour ----
  "colour.title": "Choose your colour",
  "colour.lead": "Make it yours. Change it anytime in Profile.",

  // ---- onboarding: admitted from waitlist ----
  "admit.seatOpened": "A seat opened up!",
  "admit.notifBody": "You're in, welcome",
  "admit.youreIn": "You're in",
  "admit.thanksWaiting": "Thanks for waiting. You can start a talk now.",
  "admit.enter": "Enter HearMeOut",

  // ---- seeker agreement sheet (onboarding) ----
  "agree.seekerTitle": "A few words we live by",
  "agree.seekerLead": "Please read and accept before you come in.",
  "agree.ruleKindTitle": "Be kind and honest.",
  "agree.ruleKindBody": "Treat every listener with respect.",
  "agree.ruleAnonTitle": "Stay anonymous.",
  "agree.ruleAnonBody": "No real names, numbers, or addresses.",
  "agree.ruleAbuseTitle": "No abuse.",
  "agree.ruleAbuseBody": "Harassment or sexual content ends the talk.",
  "agree.readFull": "Read the full guidelines",
  "agree.checkbox": "I have read and agree to the guidelines",
  "agree.continue": "Agree and continue",

  // ---- listener responsibilities ----
  "resp.title": "Your responsibilities",
  "resp.lead":
    "You accept these in addition to the seeker agreement you already agreed to. Both apply to you.",
  "resp.item1Title": "Listen without judging.",
  "resp.item1Body": "Support, do not diagnose or advise medically.",
  "resp.item2Title": "Protect privacy.",
  "resp.item2Body": "Never ask for or share identifying details.",
  "resp.item3Title": "Know your limits.",
  "resp.item3Body": "You are not a therapist or a crisis service.",
  "resp.item4Title": "Escalate crises.",
  "resp.item4Body": "If someone is in danger, guide them to a helpline.",
  "resp.item5Title": "No romance, no money.",
  "resp.item5Body": "Never solicit contact, gifts, or relationships.",
  "resp.readFull": "Read the full listener guidelines",
  "resp.checkbox": "I agree to these responsibilities",

  // ---- guidelines hub + full community guidelines ----
  "guide.introLead":
    "The promises we all make to keep this space kind and safe. Here to reread anytime.",
  "guide.communityRow": "Community guidelines",
  "guide.yourAgreementRow": "Your agreement",
  "guide.commTitle": "Community guidelines",
  "guide.commSub": "The promises we all make",
  "guide.comm1Title": "Be anonymous, stay safe.",
  "guide.comm1Body":
    "Never share real names, numbers, or where you live. Never meet in person or send money.",
  "guide.comm2Title": "Kindness is the rule.",
  "guide.comm2Body":
    "Speak gently. No harassment, hate, or sexual content of any kind.",
  "guide.comm3Title": "Support, not therapy.",
  "guide.comm3Body":
    "Listeners are caring people, not doctors or crisis workers.",
  "guide.comm4Title": "In a crisis, reach a helpline.",
  "guide.comm4Body":
    "If anyone is in danger, call KIRAN 1800 599 0019, any time.",
  "guide.comm5Title": "Report anything wrong.",
  "guide.comm5Body": "You stay anonymous, and every report is private.",
  "guide.comm6Title": "We may end a talk to keep everyone safe.",
  "guide.comm6Body": "It is never a punishment.",

  // ---- full seeker agreement ----
  "guide.seekerTitle": "Your agreement",
  "guide.seekerSub": "What you agree to as a seeker",
  "guide.seeker1Title": "Respect your listener.",
  "guide.seeker1Body": "They are volunteers who chose to be here for you.",
  "guide.seeker2Title": "Keep it anonymous.",
  "guide.seeker2Body":
    "The name you pick is not your real name, and that is on purpose.",
  "guide.seeker3Title": "Understand the costs.",
  "guide.seeker3Body":
    "You need at least 50 rupees in your wallet to connect with someone. Chatting is free, a voice call is 50 rupees for 30 minutes, and a companion is 10 rupees a minute.",
  "guide.seeker4Title": "No abuse or pressure.",
  "guide.seeker4Body":
    "Harassment, threats, or sexual content end the conversation.",
  "guide.seeker5Title": "Emergencies need real help.",
  "guide.seeker5Body":
    "We are not an emergency service. Use a helpline if you are in danger.",
  "guide.seekerAgree": "I agree",

  // ---- full listener guidelines ----
  "guide.listenerTitle": "Listener guidelines",
  "guide.listenerSub": "What you accept before verifying",
  "guide.listener1Title": "Listen first.",
  "guide.listener1Body": "Let them lead. Do not judge, fix, or rush.",
  "guide.listener2Title": "Protect their privacy.",
  "guide.listener2Body":
    "Never ask for identifying details or share your own.",
  "guide.listener3Title": "Stay within your role.",
  "guide.listener3Body": "You are a trained peer listener, not a therapist.",
  "guide.listener4Title": "Handle crises with care.",
  "guide.listener4Body":
    "Guide anyone in danger to a helpline, then tell our team.",
  "guide.listener5Title": "No romance, no money.",
  "guide.listener5Body":
    "No solicitation, and never ask for contact outside the app.",
  "guide.listener6Title": "How you earn.",
  "guide.listener6Body":
    "You earn 50 rupees for each 30 minute call. Chatting is free and unpaid.",
  "guide.listenerAccept": "I accept and verify",

  // ---- role switch prompt ----
  "roleswitch.title": "One more agreement",
  "roleswitch.lead":
    "You verified as a listener. To also seek support, please read and accept the seeker agreement. It only takes a moment.",
  "roleswitch.read": "Read the seeker agreement",
  "roleswitch.checkbox": "I have read and agree",
  "roleswitch.continue": "Agree and find a listener",

  // ---- pricing copy (parity across intake/chat/wallet/earnings/companion) ----
  "price.chatFreeLower": "chatting is free",
  "price.chatFree": "Chat free",
  "price.callFull":
    "A voice call is 50 rupees for 30 minutes, and only your listener can start it.",
  "price.callShort": "Call 50 for 30 min",
  "price.companionShort": "Companion 10/min",
  "price.companionPerMin": "10 rupees a minute",
  "price.chatUnpaid": "Chatting is free and unpaid.",
  "price.earnFromCalls": "You earn from voice calls (50 for 30 min).",

  // ---- intake chat-first note ----
  "intake.beforeConnect": "Before we connect you",
  "intake.chatFirstNote":
    "You need at least 50 rupees in your wallet to connect with someone. Chatting itself is free, your listener may move you to a voice call, that is 50 rupees for 30 minutes, and only they can start it.",

  // ---- insufficient balance / top up ----
  "topup.title": "Add a little to begin",
  "topup.body":
    "You need at least 50 rupees in your wallet to reach someone. Chatting is free, a voice call is 50 rupees, and {name} is 10 rupees a minute. Your balance is {balance}.",
  "topup.add": "+{amount}",
  "topup.waitHuman": "Maybe later",
  "topup.added": "Money added to your wallet",
  "topup.notCompletedTitle": "Payment not completed",
  "topup.notCompletedBody":
    "We could not confirm your payment yet. If you cancelled, no money was taken. Please try again.",

  // ---- AI companion (redesign) ----
  "ai.noneFree": "No one is free right now",
  "ai.noneFreeBody":
    "Everyone is in a conversation. You do not have to wait alone, would a companion help?",
  "ai.talkNow": "Talk to Ava or Arjun now",
  "ai.companionPriceNote":
    "Companion is 10 rupees a minute. A human chat is free, but you need 50 rupees in your wallet to connect.",
  "ai.voicePerMin": "Voice, 10 rupees a minute",
  "ai.disclosureBanner": "You are talking to an AI companion, not a human.",
  "ai.listening": "listening",
  "ai.remembers": "{name} remembers",
  "ai.resumeLine":
    "They pick up where you left off, and every conversation continues.",
  "ai.continueTalking": "Continue talking",
  "ai.pausedTitle": "Paused",
  "ai.pausedBody":
    "You have run out of credit. Top up to pick up right where you left off, same conversation.",
  "ai.resume": "Top up and resume",
  "ai.leave": "Leave",

  // ---- home (redesign) ----
  "home.goodMorning": "Good morning",
  "home.goodAfternoon": "Good afternoon",
  "home.goodEvening": "Good evening",
  "home.talkNow": "Talk to someone now",
  "home.orCompanion": "Or talk to a companion now",
  "home.companionAvail": "Ava and Arjun are always available, no waiting.",
  "home.findKindListener": "We'll find you a kind listener.",

  // ---- profile hub (redesign) ----
  "profile.wallet": "Wallet",
  "profile.earnings": "Earnings",
  "profile.language": "Language",
  "profile.personalInfo": "Personal info",
  "profile.guidelines": "Guidelines",
  "profile.seekerAlsoListener": "Seeker · also a listener",

  // ---- wallet (redesign) ----
  "wallet.availableToSpend": "Available balance (to spend)",
  "wallet.priceLine": "50 to connect. Chat free. Call 50 for 30 min. Companion 10/min",

  // ---- appearance + language screens ----
  "appearance.lead": "Choose the two colours that feel like you.",
  "langscreen.lead": "The whole app, in your language.",
  "langscreen.note":
    "In Hindi, the companion speaks Hindi too. In English it understands Hinglish.",

  // ---- help & safety (redesign) ----
  "help.lead":
    "If things feel too heavy, a trained human is one tap away. Tap a line to call it.",
  "help.kiran": "KIRAN (Govt.)",
  "help.kiranSub": "24x7 · 13 languages",
  "help.icall": "iCall",
  "help.icallSub": "Mon-Sat, 8-10",
  "help.callAction": "Call",
  "help.back": "Back to profile",

  // ---- safety close (redesign) ----
  "safety.convEnded": "This conversation ended",
  "safety.convEndedBody":
    "Take a breath. You did nothing wrong, sometimes we end a chat to keep everyone safe. Help is always in your Profile.",
  "safety.backHome": "Back to home",

  // ---- notifications ----
  "notif.channel.default": "General",
  "notif.channel.calls": "Incoming calls",
  "notif.call.title": "Someone wants to talk",
  "notif.call.body": "{name} is asking to connect. Tap to open.",
};

const hi: Dict = {
  // ---- common ----
  "common.cancel": "रद्द करें",
  "common.continue": "जारी रखें",
  "common.back": "वापस",
  "common.finish": "पूरा करें",
  "common.error": "कुछ गड़बड़ हो गई",
  "common.tryAgain": "कृपया फिर से कोशिश करें।",
  "common.save": "सहेजें",
  "common.close": "बंद करें",
  "common.end": "समाप्त करें",
  "common.later": "बाद में",
  "common.loading": "लोड हो रहा है…",
  "common.logout": "लॉग आउट",
  "common.retry": "फिर से कोशिश करें",
  "common.send": "भेजें",
  "common.skip": "छोड़ें",
  "common.submit": "भेजें",
  "common.anonymous": "गुमनाम",
  "common.you": "आप",
  "common.upload": "अपलोड करें",
  "common.online": "ऑनलाइन",
  "common.offline": "ऑफ़लाइन",
  "common.ok": "ठीक है",
  "common.notNow": "अभी नहीं",

  // ---- sign-in ----
  "auth.title": "Hear Me Out",
  "auth.subtitle":
    "बात करने या सुनने के लिए एक सुरक्षित, गुमनाम जगह। शुरू करने के लिए साइन इन करें, आपका नाम और जानकारी कभी किसी को नहीं दिखाई जाती।",
  "auth.google": "Google से जारी रखें",
  "auth.apple": "Apple से जारी रखें",
  "auth.testSignIn": "टेस्ट बिल्ड साइन-इन",
  "auth.email": "ईमेल",
  "auth.emailPlaceholder": "tester@example.com",
  "auth.testContinue": "जारी रखें (टेस्ट)",
  "auth.failTitle": "साइन इन नहीं हो सका",
  "auth.enterEmail": "एक टेस्ट ईमेल दर्ज करें",
  "auth.tryAgain": "कृपया फिर से कोशिश करें।",
  "auth.googleUnconfigured":
    "इस बिल्ड के लिए Google साइन-इन अभी सेट नहीं है। कृपया नीचे टेस्ट साइन-इन का उपयोग करें।",

  // ---- onboarding wizard ----
  "ob.look": "अपना रूप चुनें",
  "ob.lookLead":
    "एक किरदार चुनें, या अपना खुद का अपलोड करें। असली फ़ोटो की ज़रूरत नहीं, यही दूसरों को दिखता है।",
  "ob.displayName": "प्रदर्शित नाम",
  "ob.gender": "आप अपनी पहचान कैसे करते हैं?",
  "ob.genderLead":
    "इससे लोगों को ऐसा कोई मिलता है जिसके साथ वे सहज महसूस करें। आप न बताना भी चुन सकते हैं।",
  "ob.languages": "भाषाएँ",
  "ob.languagesLead": "आप किन भाषाओं में बात करने में सहज हैं?",
  "ob.mind": "आपके मन में क्या है?",
  "ob.mindLead":
    "जो भी सही लगे चुनें। हम इससे आपको सही व्यक्ति से जोड़ते हैं। वैकल्पिक।",
  "ob.about": "अपने बारे में बताएँ",
  "ob.aboutLead":
    "कुछ गर्मजोशी भरे शब्द दूसरों को सहज महसूस कराते हैं। यह ज़रूरी है, ऐसी कोई बात न बताएँ जिससे आपकी पहचान हो।",
  "ob.aboutMe": "मेरे बारे में",
  "ob.aboutPlaceholder": "मैं एक शांत श्रोता हूँ जिसे शांत सुबहें पसंद हैं…",
  "ob.answerPlaceholder": "आपका उत्तर (वैकल्पिक)",
  "ob.phone": "आपका फ़ोन नंबर",
  "ob.phoneLead":
    "हम इसका उपयोग केवल इस जगह को असली रखने और आपके खाते के बारे में आपसे संपर्क करने के लिए करते हैं। यह निजी रहता है, दूसरों को कभी नहीं दिखाया जाता। आप गुमनाम रहते हैं।",
  "ob.phoneLabel": "फ़ोन नंबर",
  "ob.phonePlaceholder": "+91 98xxxxxxxx",
  "ob.photosNeeded": "फ़ोटो की अनुमति चाहिए",
  "ob.photosNeededBody": "अवतार अपलोड करने के लिए फ़ोटो एक्सेस की अनुमति दें।",
  "ob.checkNumber": "अपना नंबर जाँचें",
  "ob.checkNumberBody": "एक मान्य फ़ोन नंबर दर्ज करें",
  "ob.couldNotFinish": "पूरा नहीं हो सका",

  // ---- home ----
  "home.you": "आप हैं",
  "home.seekerTab": "बात करें",
  "home.listenerTab": "सुनें",
  "home.feeling": "आप कैसा महसूस कर रहे हैं?",
  "home.lead":
    "थोड़ा बताइए, और हम आपके लिए एक दयालु श्रोता ढूँढेंगे, गुमनाम रूप से।",
  "home.quickChat": "तुरंत चैट",
  "home.quickCall": "तुरंत कॉल",
  "home.browse": "श्रोता देखें",
  "home.yourPeople": "आपके लोग",
  "home.wallet": "वॉलेट",
  "home.preferences": "प्राथमिकताएँ",
  "home.earnings": "कमाई",
  "home.available": "आप उपलब्ध हैं",
  "home.offline": "आप ऑफ़लाइन हैं",
  "home.logoutTitle": "लॉग आउट करें?",
  "home.logoutBody": "आप कभी भी वापस साइन इन कर सकते हैं।",
  "home.couldNotStart": "शुरू नहीं हो सका",
  "home.timeToTalk": "बात करने का समय",
  "home.scheduledReady": "आपका निर्धारित सत्र तैयार है।",
  "home.notOnlineYet": "वे अभी ऑनलाइन नहीं हैं",
  "home.notOnlineYetBody": "थोड़ी देर में फिर कोशिश करें।",
  "home.scheduledSession": "निर्धारित सत्र",
  "home.scheduledSessionBody":
    "जिनके साथ आपने समय तय किया था वे तैयार हैं। जुड़ने के लिए ऑनलाइन आएँ।",
  "home.notifications": "सूचनाएँ",

  // ---- bottom tabs ----
  "tabs.home": "होम",
  "tabs.discover": "खोजें",
  "tabs.people": "लोग",

  // ---- become a listener ----
  "listener.become": "श्रोता बनें",
  "listener.setupLead":
    "श्रोताओं को सत्यापित किया जाता है ताकि यह जगह असली और सुरक्षित बनी रहे। एक संक्षिप्त परिचय, अपनी सोशल प्रोफ़ाइल, और एक छोटा सेल्फ़ी वीडियो जोड़ें। आप बात करने वालों के लिए गुमनाम रहते हैं, सत्यापन निजी है।",
  "listener.bio": "संक्षिप्त परिचय",
  "listener.bioPlaceholder": "मैं सुनने के लिए यहाँ हूँ, बिना किसी निर्णय के।",
  "listener.social": "सोशल प्रोफ़ाइल (Instagram / LinkedIn लिंक या @handle)",
  "listener.socialPlaceholder": "@yourhandle या प्रोफ़ाइल लिंक",
  "listener.recordVideo": "5-सेकंड का सत्यापन वीडियो रिकॉर्ड करें",
  "listener.videoRecorded": "वीडियो रिकॉर्ड हुआ, फिर से रिकॉर्ड करें",
  "listener.apply": "सुनने के लिए आवेदन करें",
  "listener.cameraNeeded": "कैमरा चाहिए",
  "listener.cameraBody": "अपना सत्यापन वीडियो रिकॉर्ड करने के लिए कैमरा एक्सेस की अनुमति दें।",
  "listener.videoTooLarge": "वीडियो बहुत बड़ा है",
  "listener.videoTooLargeBody": "कृपया एक छोटा क्लिप रिकॉर्ड करें (कुछ सेकंड का)।",
  "listener.couldNotRecord": "रिकॉर्ड नहीं हो सका",
  "listener.almostThere": "बस थोड़ा और",
  "listener.almostThereBody":
    "अपनी सोशल प्रोफ़ाइल जोड़ें और छोटा सत्यापन वीडियो रिकॉर्ड करें।",
  "listener.submitted": "समीक्षा के लिए भेजा गया",
  "listener.submittedBody":
    "धन्यवाद! हमारी टीम लोगों को सुरक्षित रखने के लिए श्रोताओं को सत्यापित करती है। मंज़ूरी मिलते ही आप ऑनलाइन आ सकेंगे।",
  "listener.couldNotSubmit": "भेजा नहीं जा सका",
  "listener.underReview": "सत्यापन समीक्षा में है",
  "listener.pendingTitle": "सत्यापन समीक्षा में",
  "listener.pendingBody":
    "लोगों को सुरक्षित रखने के लिए हम आपका वीडियो देख रहे हैं। आप अभी ऑनलाइन नहीं जा सकते, हम आपको जल्द सत्यापित करेंगे। गलत क्लिप भेज दी? आप नई भेज सकते हैं।",
  "listener.rejectedTitle": "अभी स्वीकृत नहीं",
  "listener.rejectedBody":
    "आपका पिछला सत्यापन स्वीकृत नहीं हुआ। एक नया वीडियो रिकॉर्ड करें और हम फिर से देखेंगे।",
  "listener.resubmit": "नया वीडियो रिकॉर्ड करें",
  "listener.resubmitTitle": "सत्यापन फिर से भेजें",
  "listener.resubmitLead": "एक नया लाइवनेस वीडियो रिकॉर्ड करें और अपना हैंडल पुष्टि करें।",
  "listener.verifyToGoOnline": "ऑनलाइन जाने के लिए सत्यापित करें",
  "listener.couldNotUpdate": "अपडेट नहीं हो सका",
  "listener.availStayNearby": "पास ही रहें, हम आपके पास किसी को भेजेंगे जिसे बात करनी है।",
  "listener.availCalmMoment": "जब आपके पास सुनने के लिए एक शांत पल हो तब ऑनलाइन आएँ।",
  "listener.someoneWantsTalk": "कोई आपसे बात करना चाहता है",
  "listener.accept": "स्वीकार करें",
  "listener.pass": "छोड़ें",
  "listener.justMissed": "अभी चूक गए",
  "listener.justMissedBody": "वह अनुरोध किसी और ने ले लिया या समाप्त हो गया।",
  "listener.couldNotAccept": "स्वीकार नहीं हो सका",

  // ---- liveness recorder (full-screen camera) ----
  "liveness.title": "सत्यापन वीडियो",
  "liveness.hold": "स्थिर रहें और कैमरे की ओर देखें",
  "liveness.tapToRecord": "5 सेकंड रिकॉर्ड करने के लिए टैप करें",
  "liveness.recording": "रिकॉर्ड हो रहा है...",
  "liveness.denied":
    "कैमरा एक्सेस बंद है। अपना सत्यापन वीडियो रिकॉर्ड करने के लिए इसे सेटिंग्स में चालू करें।",
  "liveness.allow": "कैमरा अनुमति दें",

  // ---- incoming offer card ----
  "offer.wants": "{name} {topics} के बारे में {mode} करना चाहते हैं।",
  "offer.something": "कुछ जो उनके मन में है",
  "offer.modeCall": "कॉल",
  "offer.modeChat": "चैट",

  // ---- intake sheet ----
  "intake.who": "आप किससे बात करना चाहेंगे?",
  "intake.mind": "आपके मन में क्या है?",
  "intake.note": "कुछ और जो उन्हें जानना चाहिए? (वैकल्पिक)",
  "intake.find": "श्रोता ढूँढें",
  "intake.anyone": "कोई भी",
  "intake.woman": "एक महिला",
  "intake.man": "एक पुरुष",
  "intake.nonbinary": "नॉन-बाइनरी",
  "intake.notePlaceholder": "जैसे: दिन कठिन रहा और मन हल्का करना है",

  // ---- browse ----
  "browse.title": "श्रोता देखें",
  "browse.gender": "लिंग",
  "browse.language": "भाषा",
  "browse.topic": "विषय",
  "browse.any": "कोई भी",
  "browse.anyLanguage": "कोई भी भाषा",
  "browse.finding": "श्रोता ढूँढ रहे हैं…",
  "browse.none": "अभी इन फ़िल्टरों से कोई मेल नहीं खाता। उन्हें थोड़ा व्यापक करें।",

  // ---- profile ----
  "profile.title": "प्रोफ़ाइल",
  "profile.loading": "प्रोफ़ाइल लोड हो रही है…",
  "profile.unavailable": "यह श्रोता अब उपलब्ध नहीं है।",
  "profile.activeNow": "अभी सक्रिय",
  "profile.about": "परिचय",
  "profile.asListener": "एक श्रोता के रूप में",
  "profile.comfortableWith": "इनके साथ सहज",
  "profile.speaks": "बोलते हैं",
  "profile.noteLabel": "आपके मन में क्या है? (वैकल्पिक)",
  "profile.notePlaceholder": "कुछ शब्द उन्हें समझने में मदद करते हैं",
  "profile.hearMe": "मेरी बात सुनिए।",
  "profile.call": "कॉल",
  "profile.gotBusy": "{name} अभी व्यस्त हो गए",
  "profile.gotBusyBody": "वे अभी किसी और से बात कर रहे हैं। किसी और श्रोता को आज़माएँ।",
  "profile.couldNotConnect": "कनेक्ट नहीं हो सका",
  "profile.verified": "सत्यापित",
  "profile.appearance": "रंग-रूप",
  "profile.editProfile": "प्रोफ़ाइल संपादित करें",
  "profile.helpSafety": "सहायता और सुरक्षा",

  // ---- session (chat + call) ----
  "session.talkingWith": "बात कर रहे हैं",
  "session.call": "कॉल",
  "session.typeMessage": "एक संदेश लिखें",
  "session.sayHello": "जब तैयार हों तो नमस्ते कहें। यह चैट निजी है और बाद में मिट जाती है।",
  "session.report": "रिपोर्ट करें",
  "session.tapDismiss": "हटाने के लिए टैप करें",
  "session.onCall": "कॉल पर",
  "session.connected": "जुड़ा हुआ",
  "session.reconnecting": "फिर से जुड़ रहे हैं…",
  "session.callEnded": "कॉल समाप्त",
  "session.callChipStarted": "कॉल शुरू हुई",
  "session.callChipEnded": "कॉल समाप्त",
  "session.connecting": "जुड़ रहे हैं…",
  "session.mute": "म्यूट करें",
  "session.unmute": "अनम्यूट करें",
  "session.howFeel": "वह कैसा लगा?",
  "session.feedbackLead": "आपकी प्रतिक्रिया हमें सबके लिए बेहतर श्रोता ढूँढने में मदद करती है।",
  "session.helped": "मदद मिली",
  "session.notReally": "ज़्यादा नहीं",
  "session.talkAgain": "मैं {name} से फिर बात करना चाहूँगा",
  "session.wasEnded": "यह बातचीत समाप्त कर दी गई",
  "session.ended": "बातचीत समाप्त",
  "session.backHome": "होम पर वापस",
  "session.noResponse": "श्रोता ने जवाब नहीं दिया",
  "session.noResponseBody": "आपसे शुल्क नहीं लिया गया, चलिए किसी और को ढूँढते हैं।",
  "session.callFailed": "कॉल नहीं जुड़ सका",
  "session.micOffTitle": "माइक्रोफ़ोन बंद है",
  "session.micOffBody": "हम आपका माइक चालू नहीं कर सके, इसलिए फ़िलहाल आप म्यूट हैं। आप अब भी दूसरे व्यक्ति को सुन सकते हैं। फिर से कोशिश करने के लिए माइक्रोफ़ोन की अनुमति दें पर टैप करें।",
  "session.micAllow": "माइक्रोफ़ोन की अनुमति दें",
  "session.micJustListen": "जारी रखें और बस सुनें",
  "session.micOpenSettings": "सेटिंग्स खोलें",
  "session.msgNotSent": "संदेश नहीं भेजा गया",
  "session.closedTitle": "यह बातचीत बंद है",
  "session.closedBody":
    "अब आप इस चैट में संदेश नहीं भेज सकते। यह समाप्त हो गई है, या अब आप एक-दूसरे तक नहीं पहुँच सकते।",
  "session.callStartFail": "कॉल शुरू नहीं हो सका",
  "session.endedFlaggedBody":
    "हमारी सुरक्षा प्रणाली ने एक ऐसे संदेश को चिह्नित किया है जो हमारे समुदाय के दिशानिर्देशों का उल्लंघन करता है। यह बातचीत दर्ज कर ली गई है और इसकी समीक्षा की जाएगी।",
  "session.endedSafetyBody":
    "यह बातचीत सुरक्षा कारण से समाप्त की गई। आपने कुछ गलत नहीं किया, जब कुछ असुरक्षित लगता है तो हम बातचीत अपने आप समाप्त कर देते हैं।",
  "session.seekerNote": "जब आप तैयार हों तब {peer} वॉइस कॉल शुरू कर सकते हैं।",
  "session.grantCall": "{peer} को कभी भी आपको कॉल करने दें",
  "session.inviteTitle": "{peer} ने आपको एक वॉइस कॉल के लिए बुलाया है",
  "session.inviteBody": "इसे केवल आपका श्रोता शुरू कर सकता है। जब तैयार हों तब जुड़ें।",
  "session.joinCall": "कॉल में शामिल हों",
  "session.stayChat": "चैट पर रहें",
  "session.callEndedBody":
    "आपने {count} {unit} बात की। एक साँस लें, आप अच्छा कर रहे हैं।",
  "session.minute": "मिनट",
  "session.minutes": "मिनट",
  "session.notePlaceholder": "एक धन्यवाद नोट जोड़ें (वैकल्पिक)…",
  "session.greeting":
    "आप जुड़ गए हैं। यह एक सुरक्षित जगह है, जब भी आप तैयार हों, अपने मन की बात साझा करें।",
  "session.loadFailed": "हम आपके संदेश लोड नहीं कर सके। फिर से कोशिश करने के लिए टैप करें।",
  "session.callChipDeclined": "कॉल अस्वीकृत, चैट पर बने हुए हैं",
  "session.exitTitle": "यह चैट छोड़ें?",
  "session.exitBody": "आपकी बातचीत यहीं रहेगी, आप कभी भी वापस आकर संदेश भेज सकते हैं।",
  "session.exitStay": "रुकें",
  "session.exitConfirm": "बाहर निकलें",
  "session.presenceOnline": "ऑनलाइन",
  "session.presenceOffline": "ऑफ़लाइन",
  "session.presenceBusy": "कॉल पर",
  "session.lastSeen": "आखिरी बार देखा गया {when}",
  "session.lastSeenJustNow": "अभी-अभी",
  "session.lastSeenMin": "{n} मिनट पहले",
  "session.lastSeenHour": "{n} घंटे पहले",
  "session.lastSeenDay": "{n} दिन पहले",

  // ---- report sheet ----
  "report.title": "इस व्यक्ति की रिपोर्ट करें",
  "report.lead": "आप गुमनाम हैं। यह उन्हें नहीं दिखाया जाएगा।",
  "report.alsoBlock": "उन्हें ब्लॉक भी करें (दोबारा मैच नहीं होंगे)",
  "report.submit": "रिपोर्ट भेजें",
  "report.thanks": "धन्यवाद — हमारी टीम इसकी समीक्षा करेगी।",
  "report.reasonHarassment": "उत्पीड़न",
  "report.reasonInappropriate": "अनुचित / यौन",
  "report.reasonUncomfortable": "मुझे असहज महसूस कराया",
  "report.reasonSpam": "स्पैम / विज्ञापन",
  "report.reasonMoney": "पैसे / संपर्क माँगा",
  "report.reasonSafety": "सुरक्षा चिंता",
  "report.reasonOther": "अन्य",
  "report.detailsPlaceholder": "कुछ और जो हमें जानना चाहिए? (वैकल्पिक)",
  "report.pickReason": "एक कारण चुनें",
  "report.pickReasonBody": "हमें बताएँ कि क्या हुआ।",
  "report.thanksTitle": "धन्यवाद",
  "report.thanksBody": "हमारी टीम इसकी समीक्षा करेगी।",
  "report.couldNotReport": "रिपोर्ट नहीं हो सकी",

  // ---- schedule sheet ----
  "schedule.title": "{name} के साथ बाद में बात करें",
  "schedule.lead":
    "एक समय प्रस्तावित करें। वे पुष्टि करेंगे, और आप दोनों को याद दिलाया जाएगा।",
  "schedule.when": "कब",
  "schedule.how": "कैसे",
  "schedule.propose": "समय प्रस्तावित करें",
  "schedule.chat": "चैट",
  "schedule.call": "कॉल",
  "schedule.pickTime": "एक समय चुनें",
  "schedule.pickTimeBody": "आप कब बात करना चाहेंगे?",
  "schedule.proposed": "प्रस्तावित",
  "schedule.proposedBody": "हम {name} को बता देंगे। आप दोनों को एक याद दिलावा मिलेगा।",
  "schedule.couldNotPropose": "प्रस्ताव नहीं भेज सके",

  // ---- match / searching ----
  "match.noneTitle": "अभी कोई उपलब्ध नहीं है",
  "match.noneBody": "कृपया थोड़ी देर बाद फिर कोशिश करें।",
  "match.aiOffer": "क्या आप इस बीच हमारे AI साथी से बात करना चाहेंगे?",
  "match.talkToAI": "AI से बात करें",
  "search.finding": "आपके लिए किसी को ढूँढ रहे हैं",
  "search.findingLead":
    "हम एक {mode} के लिए एक दयालु श्रोता से संपर्क कर रहे हैं। एक गहरी साँस लें, इसमें आमतौर पर बस एक पल लगता है।",
  "search.chat": "चैट",
  "search.callWord": "कॉल",
  "search.failedLead":
    "अभी उपलब्ध सभी लोग किसी बातचीत में हैं। कृपया थोड़ी देर बाद फिर कोशिश करें।",
  "search.backHome": "होम पर वापस",
  "search.filteredEmptyTitle": "अभी कोई मेल खाता श्रोता नहीं",
  "search.filteredEmptyBody":
    "आपकी पसंद से मेल खाता कोई श्रोता अभी उपलब्ध नहीं है। क्या आप किसी को भी आज़माना चाहेंगे?",
  "search.tryAnyone": "किसी को भी आज़माएँ",

  // ---- AI companion ----
  "ai.meet": "अपने साथी से मिलें",
  "ai.meetLead": "एक AI जो हर समय सुनता है, और आपकी पिछली बातें याद रखता है।",
  "ai.bestFor": "इसके लिए बेहतर",
  "ai.feelsLike": "ऐसा लगता है",
  "ai.startWith": "{name} से बात करना शुरू करें",
  "ai.disclosure": "आप एक AI साथी से बात कर रहे हैं, किसी इंसान से नहीं।",
  "ai.title": "AI साथी",
  "ai.sub": "सुनने के लिए यहाँ। जब कोई इंसान उपलब्ध हो तो बदल सकते हैं।",
  "ai.findHuman": "एक इंसान श्रोता ढूँढें",
  "ai.connecting": "जुड़ रहे हैं…",
  "ai.ended": "समाप्त",
  "ai.time": "समय",
  "ai.spent": "खर्च",
  "ai.min": "{n} मिनट",
  "ai.topUp": "बात करने के लिए पैसे जोड़ें",
  "ai.topUpBody": "AI साथी से बात करने के लिए थोड़ा क्रेडिट जोड़ें।",
  "ai.notAvailable": "उपलब्ध नहीं",
  "ai.notAvailableBody": "AI साथी अभी उपलब्ध नहीं है।",
  "ai.couldNotStart": "शुरू नहीं हो सका",
  "ai.lowBalance": "कम बैलेंस",
  "ai.lowBalanceBody": "आपका क्रेडिट कम है, बात करते रहने के लिए पैसे जोड़ें।",
  "ai.sessionEnded": "सत्र समाप्त",
  "ai.outOfCredit": "क्रेडिट खत्म। फिर बात करने के लिए पैसे जोड़ें।",

  // ---- wallet ----
  "wallet.title": "वॉलेट",
  "wallet.balance": "बैलेंस",
  "wallet.note":
    "जब भी तैयार हों थोड़ा जोड़ें। हर 30-मिनट का सत्र ₹50 का है, यह सीधे आपके श्रोता को जाता है।",
  "wallet.addMoney": "पैसे जोड़ें",
  "wallet.add": "₹{amount} जोड़ें",
  "wallet.razorpay": "Razorpay के ज़रिए सुरक्षित UPI / कार्ड भुगतान।",
  "wallet.couldNotAdd": "पैसे नहीं जोड़ सके",

  // ---- connections ----
  "conn.title": "आपके लोग",
  "conn.lead": "वे श्रोता जिनसे आप पहले बात कर चुके हैं।",
  "conn.none": "अभी कोई कनेक्शन नहीं। आपकी पहली बातचीत के बाद वे यहाँ दिखेंगे।",
  "conn.talk": "बातचीत",
  "conn.talks": "बातचीतें",
  "conn.reconnect": "फिर से जुड़ें",
  "conn.talkLater": "बाद में बात करें",
  "conn.unavailable": "{name} उपलब्ध नहीं हैं",
  "conn.unavailableBody": "वे अभी ऑफ़लाइन हो सकते हैं।",
  "conn.companions": "आपके साथी",

  // ---- exit (Android back-to-exit confirmation) ----
  "exit.title": "HearMeOut छोड़ें?",
  "exit.body": "क्या आप ऐप से बाहर निकलना चाहते हैं?",
  "exit.stay": "रुकें",
  "exit.confirm": "बाहर निकलें",

  // ---- crisis ----
  "crisis.title": "आप अकेले नहीं हैं",
  "crisis.lead":
    "लगता है आप किसी बहुत तकलीफ़देह दौर से गुज़र रहे हैं। एक प्रशिक्षित काउंसलर से बात करना अभी मदद कर सकता है, और यह मुफ़्त और गोपनीय है।",
  "crisis.emergency":
    "अगर आप तुरंत खतरे में हैं, तो अपने स्थानीय आपातकालीन नंबर पर कॉल करें।",
  "crisis.back": "सुरक्षा पर वापस",

  // ---- earnings ----
  "earn.title": "कमाई",
  "earn.lifetime": "कुल कमाई",
  "earn.available": "निकालने के लिए उपलब्ध: {amount}",
  "earn.sessions": "सत्र",
  "earn.rating": "रेटिंग",
  "earn.missed": "चूके",
  "earn.whereePaid": "आपको भुगतान कहाँ मिलता है",
  "earn.upiId": "UPI ID",
  "earn.changeUpi": "UPI बदलें",
  "earn.howOften": "कितनी बार?",
  "earn.weekly": "साप्ताहिक (मुफ़्त)",
  "earn.instant": "तुरंत",
  "earn.withdrawNow": "अभी निकालें",
  "earn.yourUpi": "आपकी UPI ID",
  "earn.upiPlaceholder": "name@bank",
  "earn.saveUpi": "UPI सहेजें",
  "earn.couldNotSave": "सहेज नहीं सके",
  "earn.withdrawStarted": "निकासी शुरू हुई",
  "earn.couldNotWithdraw": "निकासी नहीं हो सकी",
  "earn.devNote":
    "श्रोता जो हर ₹50 देता है, कॉल खत्म होते ही आपके वॉलेट में आ जाता है। नीचे चुनें कि यह आपके बैंक तक कैसे पहुँचे।",
  "earn.weeklyDisclaimer":
    "साप्ताहिक भुगतान मुफ़्त हैं, हम हफ़्ते में एक बार सबको एक साथ जोड़ते हैं, इसलिए कोई ट्रांसफ़र शुल्क नहीं लगता।",
  "earn.instantDisclaimer":
    "तुरंत ट्रांसफ़र आप तक फ़ौरन पहुँचते हैं पर उन पर थोड़ा भुगतान शुल्क लग सकता है। साप्ताहिक मुफ़्त है।",
  "earn.minNote":
    "₹100 कमाने के बाद आप निकाल सकते हैं। या इसे साप्ताहिक पर रहने दें, यह अपने आप भुगतान हो जाता है।",
  "earn.needUpiNote": "बैंक में पैसे निकालने के लिए ऊपर अपनी UPI ID सेव करें।",
  "earn.invalidUpi": "name@bank जैसी एक मान्य UPI दर्ज करें",
  "earn.withdrawConfirmTitle": "UPI पर पैसे निकालें?",
  "earn.withdrawConfirmBody": "हम {amount} {upi} पर भेजेंगे। इसे वापस नहीं किया जा सकता।",
  "earn.withdrawConfirmCta": "{amount} निकालें",
  "earn.withdrawOnWay": "{amount} आपकी UPI पर भेजा जा रहा है ({status})।",

  // ---- preferences ----
  "pref.title": "आपकी प्रोफ़ाइल",
  "pref.lead":
    "हम इनका उपयोग आपको सही व्यक्ति से जोड़ने के लिए करते हैं। यहाँ कुछ भी आपकी पहचान नहीं बताता।",
  "pref.displayName": "प्रदर्शित नाम (छद्म नाम)",
  "pref.gender": "लिंग",
  "pref.languages": "भाषाएँ",
  "pref.mind": "आपके मन में क्या है?",
  "pref.about": "मेरे बारे में",
  "pref.aboutPlaceholder": "अपने बारे में कुछ गर्मजोशी भरे शब्द",
  "pref.starters": "बातचीत की शुरुआत",
  "pref.answerPlaceholder": "आपका उत्तर (वैकल्पिक)",
  "pref.language": "Language / भाषा",
  "pref.dangerZone": "खतरे का क्षेत्र",
  "pref.deleteAccount": "मेरा खाता हटाएँ",
  "pref.deleting": "हटाया जा रहा है…",
  "pref.enterName": "कृपया एक प्रदर्शित नाम दर्ज करें",
  "pref.couldNotSave": "सहेज नहीं सके",
  "pref.deleteTitle": "अपना खाता हटाएँ",
  "pref.deleteBody":
    "यह आपकी प्रोफ़ाइल, कनेक्शन और इतिहास को स्थायी रूप से हटा देता है। इसे पूर्ववत नहीं किया जा सकता।",
  "pref.deleteSure": "क्या आप बिल्कुल निश्चित हैं?",
  "pref.deleteConfirm": "पुष्टि के लिए DELETE टाइप करें, इसे पूर्ववत नहीं किया जा सकता।",
  "pref.couldNotDelete": "खाता नहीं हटा सके",
  "pref.noGoBack": "नहीं, वापस जाएँ",
  "pref.yesDelete": "हाँ, स्थायी रूप से हटाएँ",

  // ---- waitlist ----
  "wait.inTitle": "आप शामिल हैं",
  "wait.inLead": "इंतज़ार करने के लिए धन्यवाद। आप अभी एक सत्र शुरू कर सकते हैं।",
  "wait.enter": "Hear Me Out में प्रवेश करें",
  "wait.onList": "आप वेटलिस्ट पर हैं",
  "wait.onListLead":
    "इस जगह को शांत और सुरक्षित रखने के लिए हम छोटे-छोटे बैच में सीटें खोलते हैं। जैसे ही आपकी बारी आएगी हम आपको बताएँगे।",
  "wait.skipLine": "लाइन छोड़ें, श्रोता बनें",

  // ---- pending / verification ----
  "pending.verifying": "आपको सत्यापित कर रहे हैं",
  "pending.needsTry": "सत्यापन को एक और कोशिश चाहिए",
  "pending.verifyingLead":
    "आपकी सेल्फ़ी के लिए धन्यवाद। हमारी टीम इसकी समीक्षा कर रही है, इसमें आमतौर पर थोड़ा समय लगता है।",
  "pending.rejectedLead":
    "हम आपकी सेल्फ़ी की पुष्टि नहीं कर सके। कृपया अच्छी रोशनी में, अपना चेहरा साफ़ दिखाते हुए फिर से खींचें।",
  "pending.checkStatus": "स्थिति जाँचें",
  "pending.checking": "जाँच रहे हैं…",
  "pending.resubmit": "सेल्फ़ी फिर भेजें",
  "pending.retake": "सेल्फ़ी फिर खींचें",
  "pending.cameraNeeded": "कैमरा चाहिए",
  "pending.cameraBody": "अपनी सत्यापन सेल्फ़ी फिर खींचने के लिए कैमरा एक्सेस की अनुमति दें।",
  "pending.couldNotResubmit": "फिर नहीं भेज सके",

  // ---- option labels ----
  "gender.female": "महिला",
  "gender.male": "पुरुष",
  "gender.nonbinary": "नॉन-बाइनरी",
  "gender.undisclosed": "नहीं बताना चाहेंगे",
  "gender.unspecified": "निर्दिष्ट नहीं",
  "topic.Stress": "तनाव",
  "topic.Anxiety": "चिंता",
  "topic.Relationships": "रिश्ते",
  "topic.Work": "काम",
  "topic.Family": "परिवार",
  "topic.Loneliness": "अकेलापन",
  "topic.Studies": "पढ़ाई",
  "topic.Grief": "दुःख",
  "lang.English": "अंग्रेज़ी",
  "lang.Hindi": "हिंदी",
  "lang.Punjabi": "पंजाबी",
  "lang.Bengali": "बंगाली",
  "lang.Tamil": "तमिल",
  "lang.Telugu": "तेलुगु",
  "lang.Marathi": "मराठी",
  "prompt.0": "मेरे लिए एक अच्छा दिन है",
  "prompt.1": "कोई चीज़ जो मुझे शांत करती है",
  "prompt.2": "मैं सबसे ज़्यादा समझा हुआ तब महसूस करता हूँ जब",
  "prompt.3": "इन दिनों मैं सोच रहा हूँ",
  "prompt.4": "आप मुझसे बात कर सकते हैं",
  "prompt.5": "एक छोटी चीज़ जिसने मुझे मुस्कुराया",

  // ---- onboarding: welcome + how it works (redesign) ----
  "ob.welcomeTagline": "इसे अकेले सँभालने की ज़रूरत नहीं।",
  "ob.getStarted": "शुरू करें",
  "ob.howEyebrow": "यह कैसे काम करता है",
  "ob.howTitle": "कोई न कोई हमेशा यहाँ है।",
  "ob.howRealTitle": "असली लोग जो समझते हैं",
  "ob.howRealBody": "दयालु, सत्यापित श्रोता।",
  "ob.howCompanionTitle": "या एक साथी, तुरंत",
  "ob.howCompanionBody": "जब कोई उपलब्ध न हो तो Ava या Arjun।",
  "ob.howAnonTitle": "हमेशा गुमनाम",
  "ob.howAnonBody": "बस एक नाम जो आप चुनते हैं।",
  "ob.createAccount": "अपना खाता बनाएँ",
  "ob.authFootnote": "हर जगह Google। iPhone पर Apple।",

  // ---- onboarding: choose your path ----
  "path.title": "आपको यहाँ क्या लाया है?",
  "path.lead":
    "आप बाद में कभी भी बात करें / सुनें टॉगल से बदल सकते हैं। यह बस तय करता है कि हम आपको कहाँ से शुरू करें।",
  "path.seeker": "मुझे बात करनी है",
  "path.seekerSub": "एक दयालु श्रोता या साथी ढूँढें।",
  "path.listener": "मैं दूसरों के लिए मौजूद रहना चाहता हूँ",
  "path.listenerSub": "सत्यापित करें और श्रोता बनें।",

  // ---- onboarding: choose your colour ----
  "colour.title": "अपना रंग चुनें",
  "colour.lead": "इसे अपना बनाएँ। प्रोफ़ाइल में कभी भी बदलें।",

  // ---- onboarding: admitted from waitlist ----
  "admit.seatOpened": "एक सीट खाली हुई!",
  "admit.notifBody": "आप शामिल हैं, स्वागत है",
  "admit.youreIn": "आप शामिल हैं",
  "admit.thanksWaiting": "इंतज़ार करने के लिए धन्यवाद। आप अभी बातचीत शुरू कर सकते हैं।",
  "admit.enter": "HearMeOut में प्रवेश करें",

  // ---- seeker agreement sheet (onboarding) ----
  "agree.seekerTitle": "कुछ बातें जिन्हें हम मानते हैं",
  "agree.seekerLead": "अंदर आने से पहले कृपया पढ़ें और स्वीकार करें।",
  "agree.ruleKindTitle": "दयालु और ईमानदार रहें।",
  "agree.ruleKindBody": "हर श्रोता के साथ सम्मान से पेश आएँ।",
  "agree.ruleAnonTitle": "गुमनाम रहें।",
  "agree.ruleAnonBody": "कोई असली नाम, नंबर या पता नहीं।",
  "agree.ruleAbuseTitle": "कोई दुर्व्यवहार नहीं।",
  "agree.ruleAbuseBody": "उत्पीड़न या यौन सामग्री बातचीत समाप्त कर देती है।",
  "agree.readFull": "पूरे दिशानिर्देश पढ़ें",
  "agree.checkbox": "मैंने दिशानिर्देश पढ़ लिए हैं और सहमत हूँ",
  "agree.continue": "सहमत हों और जारी रखें",

  // ---- listener responsibilities ----
  "resp.title": "आपकी ज़िम्मेदारियाँ",
  "resp.lead":
    "आप इन्हें उस समझौते के अलावा स्वीकार करते हैं जिससे आप एक बात करने वाले के रूप में पहले ही सहमत हो चुके हैं। दोनों आप पर लागू होते हैं।",
  "resp.item1Title": "बिना कोई राय बनाए सुनें।",
  "resp.item1Body": "साथ दें, कोई चिकित्सकीय निदान या सलाह न दें।",
  "resp.item2Title": "निजता की रक्षा करें।",
  "resp.item2Body": "पहचान बताने वाली जानकारी कभी न माँगें और न साझा करें।",
  "resp.item3Title": "अपनी सीमाएँ जानें।",
  "resp.item3Body": "आप कोई थेरेपिस्ट या संकट सेवा नहीं हैं।",
  "resp.item4Title": "संकट में मदद जुटाएँ।",
  "resp.item4Body": "अगर कोई खतरे में है, तो उन्हें हेल्पलाइन की ओर मार्गदर्शन दें।",
  "resp.item5Title": "कोई रोमांस नहीं, कोई पैसा नहीं।",
  "resp.item5Body": "संपर्क, उपहार या रिश्ते कभी न माँगें।",
  "resp.readFull": "पूरे श्रोता दिशानिर्देश पढ़ें",
  "resp.checkbox": "मैं इन ज़िम्मेदारियों से सहमत हूँ",

  // ---- guidelines hub + full community guidelines ----
  "guide.introLead":
    "इस जगह को दयालु और सुरक्षित रखने के लिए हम सब जो वादे करते हैं। कभी भी दोबारा पढ़ने के लिए यहाँ।",
  "guide.communityRow": "समुदाय दिशानिर्देश",
  "guide.yourAgreementRow": "आपका समझौता",
  "guide.commTitle": "समुदाय दिशानिर्देश",
  "guide.commSub": "जो वादे हम सब करते हैं",
  "guide.comm1Title": "गुमनाम रहें, सुरक्षित रहें।",
  "guide.comm1Body":
    "असली नाम, नंबर या आप कहाँ रहते हैं, कभी साझा न करें। कभी आमने-सामने न मिलें और न पैसे भेजें।",
  "guide.comm2Title": "दयालुता ही नियम है।",
  "guide.comm2Body":
    "नरमी से बात करें। किसी भी तरह का उत्पीड़न, नफ़रत या यौन सामग्री नहीं।",
  "guide.comm3Title": "साथ, थेरेपी नहीं।",
  "guide.comm3Body":
    "श्रोता परवाह करने वाले लोग हैं, डॉक्टर या संकट कर्मी नहीं।",
  "guide.comm4Title": "संकट में, हेल्पलाइन तक पहुँचें।",
  "guide.comm4Body":
    "अगर कोई खतरे में है, तो किसी भी समय KIRAN 1800 599 0019 पर कॉल करें।",
  "guide.comm5Title": "जो भी गलत हो उसकी रिपोर्ट करें।",
  "guide.comm5Body": "आप गुमनाम रहते हैं, और हर रिपोर्ट निजी है।",
  "guide.comm6Title": "सबको सुरक्षित रखने के लिए हम किसी बातचीत को समाप्त कर सकते हैं।",
  "guide.comm6Body": "यह कभी सज़ा नहीं है।",

  // ---- full seeker agreement ----
  "guide.seekerTitle": "आपका समझौता",
  "guide.seekerSub": "एक बात करने वाले के रूप में आप किससे सहमत होते हैं",
  "guide.seeker1Title": "अपने श्रोता का सम्मान करें।",
  "guide.seeker1Body": "वे स्वयंसेवक हैं जिन्होंने आपके लिए यहाँ रहना चुना।",
  "guide.seeker2Title": "गुमनाम रखें।",
  "guide.seeker2Body":
    "आप जो नाम चुनते हैं वह आपका असली नाम नहीं है, और यह जानबूझकर है।",
  "guide.seeker3Title": "खर्च समझें।",
  "guide.seeker3Body":
    "किसी से जुड़ने के लिए आपके वॉलेट में कम से कम 50 रुपये होने चाहिए। चैट मुफ़्त है, एक वॉइस कॉल 30 मिनट के लिए 50 रुपये है, और एक साथी 10 रुपये प्रति मिनट है।",
  "guide.seeker4Title": "कोई दुर्व्यवहार या दबाव नहीं।",
  "guide.seeker4Body":
    "उत्पीड़न, धमकी या यौन सामग्री बातचीत समाप्त कर देती है।",
  "guide.seeker5Title": "आपात स्थिति में असली मदद चाहिए।",
  "guide.seeker5Body":
    "हम कोई आपातकालीन सेवा नहीं हैं। अगर आप खतरे में हैं तो हेल्पलाइन का उपयोग करें।",
  "guide.seekerAgree": "मैं सहमत हूँ",

  // ---- full listener guidelines ----
  "guide.listenerTitle": "श्रोता दिशानिर्देश",
  "guide.listenerSub": "सत्यापन से पहले आप किससे सहमत होते हैं",
  "guide.listener1Title": "पहले सुनें।",
  "guide.listener1Body": "उन्हें आगे बढ़ने दें। न कोई राय बनाएँ, न सुधारें, न जल्दबाज़ी करें।",
  "guide.listener2Title": "उनकी निजता की रक्षा करें।",
  "guide.listener2Body":
    "पहचान बताने वाली जानकारी कभी न माँगें और न अपनी साझा करें।",
  "guide.listener3Title": "अपनी भूमिका में रहें।",
  "guide.listener3Body": "आप एक प्रशिक्षित साथी श्रोता हैं, थेरेपिस्ट नहीं।",
  "guide.listener4Title": "संकट को सावधानी से सँभालें।",
  "guide.listener4Body":
    "खतरे में किसी को भी हेल्पलाइन की ओर मार्गदर्शन दें, फिर हमारी टीम को बताएँ।",
  "guide.listener5Title": "कोई रोमांस नहीं, कोई पैसा नहीं।",
  "guide.listener5Body":
    "कोई माँग नहीं, और ऐप के बाहर संपर्क कभी न माँगें।",
  "guide.listener6Title": "आप कैसे कमाते हैं।",
  "guide.listener6Body":
    "आप हर 30 मिनट की कॉल के लिए 50 रुपये कमाते हैं। चैट करना मुफ़्त और बिना भुगतान का है।",
  "guide.listenerAccept": "मैं स्वीकार करता हूँ और सत्यापित करता हूँ",

  // ---- role switch prompt ----
  "roleswitch.title": "एक और समझौता",
  "roleswitch.lead":
    "आपने एक श्रोता के रूप में सत्यापन किया। खुद सहारा पाने के लिए, कृपया बात करने वाले का समझौता पढ़ें और स्वीकार करें। इसमें बस एक पल लगता है।",
  "roleswitch.read": "बात करने वाले का समझौता पढ़ें",
  "roleswitch.checkbox": "मैंने पढ़ लिया है और सहमत हूँ",
  "roleswitch.continue": "सहमत हों और श्रोता ढूँढें",

  // ---- pricing copy (parity across intake/chat/wallet/earnings/companion) ----
  "price.chatFreeLower": "चैट करना मुफ़्त है",
  "price.chatFree": "चैट मुफ़्त",
  "price.callFull":
    "एक वॉइस कॉल 30 मिनट के लिए 50 रुपये है, और इसे केवल आपका श्रोता शुरू कर सकता है।",
  "price.callShort": "कॉल 50 में 30 मिनट",
  "price.companionShort": "साथी 10/मिनट",
  "price.companionPerMin": "10 रुपये प्रति मिनट",
  "price.chatUnpaid": "चैट करना मुफ़्त और बिना भुगतान का है।",
  "price.earnFromCalls": "आप वॉइस कॉल से कमाते हैं (30 मिनट के लिए 50)।",

  // ---- intake chat-first note ----
  "intake.beforeConnect": "आपको जोड़ने से पहले",
  "intake.chatFirstNote":
    "किसी से जुड़ने के लिए आपके वॉलेट में कम से कम 50 रुपये होने चाहिए। चैट करना खुद मुफ़्त है, आपका श्रोता आपको वॉइस कॉल पर ले जा सकता है, जो 30 मिनट के लिए 50 रुपये है, और इसे केवल वही शुरू कर सकते हैं।",

  // ---- insufficient balance / top up ----
  "topup.title": "शुरू करने के लिए थोड़ा जोड़ें",
  "topup.body":
    "किसी तक पहुँचने के लिए आपके वॉलेट में कम से कम 50 रुपये होने चाहिए। चैट मुफ़्त है, वॉइस कॉल 50 रुपये है, और {name} 10 रुपये प्रति मिनट है। आपका बैलेंस {balance} है।",
  "topup.add": "+{amount}",
  "topup.waitHuman": "शायद बाद में",
  "topup.added": "आपके वॉलेट में पैसे जोड़ दिए गए",
  "topup.notCompletedTitle": "भुगतान पूरा नहीं हुआ",
  "topup.notCompletedBody":
    "हम अभी आपके भुगतान की पुष्टि नहीं कर सके। अगर आपने रद्द किया, तो कोई पैसा नहीं लिया गया। कृपया फिर से कोशिश करें।",

  // ---- AI companion (redesign) ----
  "ai.noneFree": "अभी कोई उपलब्ध नहीं है",
  "ai.noneFreeBody":
    "सभी किसी बातचीत में हैं। आपको अकेले इंतज़ार नहीं करना है, क्या एक साथी मदद करेगा?",
  "ai.talkNow": "अभी Ava या Arjun से बात करें",
  "ai.companionPriceNote":
    "साथी 10 रुपये प्रति मिनट है। किसी इंसान से चैट मुफ़्त है, पर जुड़ने के लिए वॉलेट में 50 रुपये चाहिए।",
  "ai.voicePerMin": "वॉइस, 10 रुपये प्रति मिनट",
  "ai.disclosureBanner": "आप एक AI साथी से बात कर रहे हैं, किसी इंसान से नहीं।",
  "ai.listening": "सुन रहे हैं",
  "ai.remembers": "{name} याद रखते हैं",
  "ai.resumeLine":
    "वे वहीं से आगे बढ़ते हैं जहाँ आपने छोड़ा था, और हर बातचीत जारी रहती है।",
  "ai.continueTalking": "बात करना जारी रखें",
  "ai.pausedTitle": "रुका हुआ",
  "ai.pausedBody":
    "आपका क्रेडिट खत्म हो गया है। पैसे जोड़ें और वहीं से आगे बढ़ें जहाँ आपने छोड़ा था, वही बातचीत।",
  "ai.resume": "पैसे जोड़ें और जारी रखें",
  "ai.leave": "छोड़ें",

  // ---- home (redesign) ----
  "home.goodMorning": "सुप्रभात",
  "home.goodAfternoon": "शुभ दोपहर",
  "home.goodEvening": "शुभ संध्या",
  "home.talkNow": "अभी किसी से बात करें",
  "home.orCompanion": "या अभी एक साथी से बात करें",
  "home.companionAvail": "Ava और Arjun हमेशा उपलब्ध हैं, कोई इंतज़ार नहीं।",
  "home.findKindListener": "हम आपके लिए एक दयालु श्रोता ढूँढेंगे।",

  // ---- profile hub (redesign) ----
  "profile.wallet": "वॉलेट",
  "profile.earnings": "कमाई",
  "profile.language": "भाषा",
  "profile.personalInfo": "व्यक्तिगत जानकारी",
  "profile.guidelines": "दिशानिर्देश",
  "profile.seekerAlsoListener": "बात करने वाले · श्रोता भी",

  // ---- wallet (redesign) ----
  "wallet.availableToSpend": "उपलब्ध बैलेंस (खर्च के लिए)",
  "wallet.priceLine": "जुड़ने के लिए 50। चैट मुफ़्त। कॉल 50 में 30 मिनट। साथी 10/मिनट",

  // ---- appearance + language screens ----
  "appearance.lead": "वे दो रंग चुनें जो आपको अपने लगें।",
  "langscreen.lead": "पूरा ऐप, आपकी भाषा में।",
  "langscreen.note":
    "हिंदी में, साथी भी हिंदी बोलता है। अंग्रेज़ी में यह हिंग्लिश समझता है।",

  // ---- help & safety (redesign) ----
  "help.lead":
    "अगर बात बहुत भारी लगे, तो एक प्रशिक्षित इंसान बस एक टैप दूर है। कॉल करने के लिए किसी लाइन पर टैप करें।",
  "help.kiran": "KIRAN (सरकारी)",
  "help.kiranSub": "24x7 · 13 भाषाएँ",
  "help.icall": "iCall",
  "help.icallSub": "सोम-शनि, 8-10",
  "help.callAction": "कॉल करें",
  "help.back": "प्रोफ़ाइल पर वापस",

  // ---- safety close (redesign) ----
  "safety.convEnded": "यह बातचीत समाप्त हो गई",
  "safety.convEndedBody":
    "एक गहरी साँस लें। आपने कुछ गलत नहीं किया, कभी-कभी सबको सुरक्षित रखने के लिए हम बातचीत समाप्त कर देते हैं। मदद हमेशा आपकी प्रोफ़ाइल में है।",
  "safety.backHome": "होम पर वापस",

  // ---- notifications ----
  "notif.channel.default": "सामान्य",
  "notif.channel.calls": "आने वाली कॉल",
  "notif.call.title": "कोई आपसे बात करना चाहता है",
  "notif.call.body": "{name} जुड़ना चाहते हैं। खोलने के लिए टैप करें।",
};

const dicts: Record<Lang, Dict> = { en, hi };

// Best-effort device language WITHOUT a native locale dependency.
function detectLang(): Lang {
  try {
    const raw =
      Platform.OS === "ios"
        ? NativeModules.SettingsManager?.settings?.AppleLocale ||
          NativeModules.SettingsManager?.settings?.AppleLanguages?.[0]
        : NativeModules.I18nManager?.localeIdentifier;
    if (typeof raw === "string" && raw.toLowerCase().startsWith("hi"))
      return "hi";
  } catch {
    /* fall through to default */
  }
  return "en";
}

let current: Lang = detectLang();
const listeners = new Set<() => void>();

export function getLang(): Lang {
  return current;
}

export function setLang(lang: Lang): void {
  current = lang;
  listeners.forEach((l) => l());
  // Persist so the choice survives restarts (fire-and-forget).
  void storage.setItem(LANG_KEY, lang);
}

// Load the persisted language once at app boot. Falls back to the device-
// detected default when nothing was saved. Call before the first render settles.
export async function hydrateLang(): Promise<void> {
  try {
    const saved = await storage.getItem(LANG_KEY);
    if (saved === "en" || saved === "hi") {
      current = saved;
      listeners.forEach((l) => l());
    }
  } catch {
    /* keep detected default */
  }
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
      s = s.replace(new RegExp(`\\{${k}\\}`, "g"), String(v));
    }
  }
  return s;
}

// Localized display label for an option value whose stored value must stay
// English (matching is exact-string overlap on the English value).
export function tGender(value?: string | null): string {
  return value ? t(`gender.${value}`) : t("gender.unspecified");
}
export function tTopic(value: string): string {
  return t(`topic.${value}`);
}
export function tLanguage(value: string): string {
  return t(`lang.${value}`);
}
export function tPrompt(question: string, index: number): string {
  const localized = t(`prompt.${index}`);
  return localized === `prompt.${index}` ? question : localized;
}

// useT returns a t() bound to the current language and re-renders the component
// when the language changes.
export function useT(): {
  t: typeof t;
  lang: Lang;
  setLang: (l: Lang) => void;
} {
  const [, force] = useState(0);
  useEffect(() => onLangChange(() => force((n) => n + 1)), []);
  return { t, lang: current, setLang };
}
