import { useRouter } from "expo-router";
import { useState } from "react";
import {
  Keyboard,
  KeyboardAvoidingView,
  Platform,
  StyleSheet,
  TouchableWithoutFeedback,
  View,
} from "react-native";
import { appAlert } from "@/components/AppAlert";
import { Button } from "@/components/Button";
import { BreathingOrb } from "@/components/BreathingOrb";
import { Screen } from "@/components/Screen";
import { TextField } from "@/components/TextField";
import { Txt } from "@/components/Text";
import { api, ApiRequestError } from "@/lib/api";
import { isPlausiblePhone, normalizePhone } from "@/lib/phone";
import { spacing } from "@/theme";

export default function PhoneScreen() {
  const router = useRouter();
  const [phone, setPhone] = useState("");
  const [loading, setLoading] = useState(false);

  const onContinue = async () => {
    const e164 = normalizePhone(phone);
    if (!isPlausiblePhone(e164)) {
      appAlert("Enter a valid phone number");
      return;
    }
    setLoading(true);
    try {
      await api.requestOtp(e164);
      router.push({ pathname: "/(auth)/verify", params: { phone: e164 } });
    } catch (e) {
      const msg =
        e instanceof ApiRequestError ? e.message : "Something went wrong";
      appAlert("Could not send code", msg);
    } finally {
      setLoading(false);
    }
  };

  return (
    <Screen>
      <KeyboardAvoidingView
        style={styles.flex}
        behavior={Platform.OS === "ios" ? "padding" : undefined}
      >
        <TouchableWithoutFeedback onPress={Keyboard.dismiss} accessible={false}>
          <View style={styles.container}>
            <View style={styles.brand}>
              <BreathingOrb size={44} />
            </View>
            <View style={styles.header}>
              <Txt variant="title">Hear Me Out</Txt>
              <Txt variant="muted" style={styles.subtitle}>
                A safe, anonymous space to talk, or to listen. Enter your number
                to begin. We never show it to anyone.
              </Txt>
            </View>

            <TextField
              label="Phone number"
              value={phone}
              onChangeText={setPhone}
              placeholder="+91 98xxxxxxxx"
              keyboardType="phone-pad"
              autoFocus
            />

            <Button label="Send code" onPress={onContinue} loading={loading} />
          </View>
        </TouchableWithoutFeedback>
      </KeyboardAvoidingView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  container: { flex: 1, justifyContent: "center", gap: spacing.xl },
  brand: { alignItems: "center", marginBottom: spacing.md },
  header: { gap: spacing.md },
  subtitle: { lineHeight: 22 },
});
