import { useLocalSearchParams, useRouter } from "expo-router";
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
import { Screen } from "@/components/Screen";
import { TextField } from "@/components/TextField";
import { Txt } from "@/components/Text";
import { ApiRequestError } from "@/lib/api";
import { useAuth } from "@/store/auth";
import { spacing } from "@/theme";

export default function VerifyScreen() {
  const router = useRouter();
  const { phone } = useLocalSearchParams<{ phone: string }>();
  const login = useAuth((s) => s.login);

  const [code, setCode] = useState("");
  const [loading, setLoading] = useState(false);

  const onVerify = async () => {
    if (code.length < 4 || !phone) {
      appAlert("Enter the code we sent you");
      return;
    }
    setLoading(true);
    try {
      const account = await login(phone, code);
      // New users finish identity setup first; returning users go straight in.
      router.replace(account.onboarded ? "/(app)/home" : "/(onboard)/wizard");
    } catch (e) {
      const msg =
        e instanceof ApiRequestError ? e.message : "Something went wrong";
      appAlert("Could not verify", msg);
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
            <View style={styles.header}>
              <Txt variant="heading">Enter your code</Txt>
              <Txt variant="muted">We sent a 6-digit code to {phone}.</Txt>
            </View>

            <TextField
              label="Verification code"
              value={code}
              onChangeText={setCode}
              placeholder="123456"
              keyboardType="number-pad"
              maxLength={6}
              autoFocus
            />

            <Button
              label="Verify & continue"
              onPress={onVerify}
              loading={loading}
            />
          </View>
        </TouchableWithoutFeedback>
      </KeyboardAvoidingView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  container: { flex: 1, justifyContent: "center", gap: spacing.lg },
  header: { gap: spacing.sm },
});
