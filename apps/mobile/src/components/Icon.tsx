import { Ionicons } from "@expo/vector-icons";
import { colors } from "@/theme";

type IoniconName = keyof typeof Ionicons.glyphMap;

interface Props {
  name: IoniconName;
  size?: number;
  color?: string;
}

/**
 * Single icon primitive for the whole app, backed by Ionicons. Replaces the ad
 * hoc Unicode glyphs / emoji (⋮ ★ ✓ 👍) that rendered inconsistently across
 * OS + font. Defaults to the muted text color; pass `color` to override.
 */
export function Icon({ name, size = 20, color = colors.textMuted }: Props) {
  return <Ionicons name={name} size={size} color={color} />;
}
