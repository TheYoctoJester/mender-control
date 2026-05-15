import { useTheme, setTheme, type Theme } from "./theme";
import { MenuLabel, MenuRadioGroup, MenuRadioItem } from "./Menu";

// ThemeMenuItems renders the Light / Dark / Auto switch as a Radix
// radio group spliced into the user-menu dropdown. Lives in its own
// file so AppShell and EndUserShell can splice it in without
// duplicating the machinery — the surrounding dropdowns are
// otherwise role-specific enough that consolidating them isn't
// worth it.
//
// "Auto" follows the OS via prefers-color-scheme; while it's the
// active row, a small "system: light|dark" hint exposes which way
// the system is currently leaning.
export function ThemeMenuItems() {
  const { theme, resolved } = useTheme();
  return (
    <>
      <MenuLabel>Theme</MenuLabel>
      <MenuRadioGroup value={theme} onValueChange={(v) => setTheme(v as Theme)}>
        <MenuRadioItem value="light">Light</MenuRadioItem>
        <MenuRadioItem value="dark">Dark</MenuRadioItem>
        <MenuRadioItem value="auto">
          <span className="flex items-baseline gap-2">
            <span>Auto</span>
            {theme === "auto" ? (
              <span className="text-[0.65rem] text-slate-400 dark:text-slate-500">
                system: {resolved}
              </span>
            ) : null}
          </span>
        </MenuRadioItem>
      </MenuRadioGroup>
    </>
  );
}
