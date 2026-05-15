import { useTheme, setTheme, type Theme } from "./theme";
import { MenuItem, MenuLabel } from "./Menu";

// ThemeMenuItems renders the Light / Dark / Auto switch as a tight
// block of MenuItems suitable for dropping into the user-menu
// dropdown in either shell. Lives in its own file so both AppShell
// and EndUserShell can splice it in without duplicating the
// machinery — the dropdowns themselves are otherwise role-specific
// enough that consolidating them isn't worth it.
//
// Auto follows the OS via prefers-color-scheme; the resolved mode
// (whichever Auto would pick *right now*) appears as a hint in the
// label so the user can see what the system is currently asking
// for. The check mark sits at the end of the active row.
export function ThemeMenuItems() {
  const { theme, resolved } = useTheme();
  return (
    <>
      <MenuLabel>Theme</MenuLabel>
      <ThemeRow label="Light" value="light" active={theme} />
      <ThemeRow label="Dark" value="dark" active={theme} />
      <ThemeRow
        label="Auto"
        value="auto"
        active={theme}
        hint={theme === "auto" ? `system: ${resolved}` : undefined}
      />
    </>
  );
}

function ThemeRow({
  label,
  value,
  active,
  hint,
}: {
  label: string;
  value: Theme;
  active: Theme;
  hint?: string;
}) {
  const isActive = active === value;
  return (
    <MenuItem
      onSelect={(e) => {
        e.preventDefault();
        setTheme(value);
      }}
    >
      <span className="flex w-full items-center justify-between gap-3">
        <span>{label}</span>
        <span className="flex items-center gap-2 text-[0.65rem] text-slate-400 dark:text-slate-500">
          {hint ?? null}
          <span aria-hidden className={isActive ? "text-slate-600 dark:text-slate-200" : "opacity-0"}>
            ✓
          </span>
        </span>
      </span>
    </MenuItem>
  );
}
