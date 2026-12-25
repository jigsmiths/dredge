import { onTestFinished, vi } from "vitest";

// Browsers leave navigator.clipboard undefined on plain HTTP pages.
export function withoutClipboard() {
  const clipboard = vi.spyOn(navigator, "clipboard", "get").mockReturnValue(undefined as unknown as Clipboard);
  onTestFinished(() => clipboard.mockRestore());
}
