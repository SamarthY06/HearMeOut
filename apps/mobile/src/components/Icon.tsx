import { Ionicons } from "@expo/vector-icons";
import { useTheme } from "@/theme/ThemeProvider";

type IoniconName = keyof typeof Ionicons.glyphMap;

interface Props {
  name: IoniconName;
  size?: number;
  color?: string;
}

/**
 * Single icon primitive for the whole app, backed by Ionicons. Replaces the ad
 * hoc Unicode glyphs / emoji (⋮ ★ ✓ 👍) that rendered inconsistently across
 * OS + font. Defaults to the active theme's muted text color; pass `color` to
 * override. Reads the runtime theme so a palette switch recolors it.
 */
export function Icon({ name, size = 20, color }: Props) {
  const { colors } = useTheme();
  return <Ionicons name={name} size={size} color={color ?? colors.textMuted} />;
}
