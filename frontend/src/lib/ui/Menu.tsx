import * as RadixMenu from "@radix-ui/react-dropdown-menu";
import type { ReactNode } from "react";
import { cn } from "./cn";

// Thin wrappers around Radix DropdownMenu so the call sites read
// like a regular component tree without the verbosity. The styling
// here is the chrome shared by every menu in the SPA — header
// menus, future row-overflow menus, etc.

export const Menu = RadixMenu.Root;

export function MenuTrigger({
  children,
  className,
  asChild,
}: {
  children: ReactNode;
  className?: string;
  asChild?: boolean;
}) {
  return (
    <RadixMenu.Trigger className={className} asChild={asChild}>
      {children}
    </RadixMenu.Trigger>
  );
}

export function MenuContent({
  children,
  align = "end",
  sideOffset = 6,
  className,
}: {
  children: ReactNode;
  align?: "start" | "center" | "end";
  sideOffset?: number;
  className?: string;
}) {
  return (
    <RadixMenu.Portal>
      <RadixMenu.Content
        align={align}
        sideOffset={sideOffset}
        className={cn(
          "z-50 min-w-[12rem] overflow-hidden rounded-md border border-slate-200 bg-white p-1 shadow-lg outline-none dark:border-slate-800 dark:bg-slate-900",
          className,
        )}
      >
        {children}
      </RadixMenu.Content>
    </RadixMenu.Portal>
  );
}

type MenuItemProps = {
  children: ReactNode;
  onSelect?: (event: Event) => void;
  disabled?: boolean;
  destructive?: boolean;
};

export function MenuItem({ children, onSelect, disabled, destructive }: MenuItemProps) {
  return (
    <RadixMenu.Item
      onSelect={onSelect}
      disabled={disabled}
      className={cn(
        "flex cursor-pointer items-center gap-2 rounded px-3 py-1.5 text-sm outline-none",
        "data-[highlighted]:bg-slate-100 dark:data-[highlighted]:bg-slate-800",
        "data-[disabled]:pointer-events-none data-[disabled]:opacity-50",
        destructive
          ? "text-red-700 data-[highlighted]:bg-red-50 dark:text-red-400 dark:data-[highlighted]:bg-red-950"
          : "text-slate-700 dark:text-slate-200",
      )}
    >
      {children}
    </RadixMenu.Item>
  );
}

export function MenuSeparator() {
  return <RadixMenu.Separator className="my-1 h-px bg-slate-200 dark:bg-slate-800" />;
}

export function MenuLabel({ children }: { children: ReactNode }) {
  return (
    <RadixMenu.Label className="px-3 pb-1 pt-1.5 text-xs uppercase tracking-wide text-slate-400">
      {children}
    </RadixMenu.Label>
  );
}

// MenuRadioGroup + MenuRadioItem expose Radix's radio-group
// primitives so a "pick one of N" submenu (e.g. the theme switch)
// emits role="menuitemradio" + aria-checked, gives the group its
// own arrow-key navigation, and reads as a radio group to screen
// readers — instead of N disconnected menu items.
export const MenuRadioGroup = RadixMenu.RadioGroup;

export function MenuRadioItem({
  value,
  children,
}: {
  value: string;
  children: ReactNode;
}) {
  return (
    <RadixMenu.RadioItem
      value={value}
      className={cn(
        "flex cursor-pointer items-center gap-2 rounded px-3 py-1.5 text-sm outline-none",
        "data-[highlighted]:bg-slate-100 dark:data-[highlighted]:bg-slate-800",
        "text-slate-700 dark:text-slate-200",
      )}
    >
      <span className="flex w-full items-center justify-between gap-3">
        <span>{children}</span>
        {/* ItemIndicator only renders for the selected row; reserve
            the column width so unchecked rows still line up. */}
        <span className="inline-flex w-3 justify-end text-slate-600 dark:text-slate-200">
          <RadixMenu.ItemIndicator>✓</RadixMenu.ItemIndicator>
        </span>
      </span>
    </RadixMenu.RadioItem>
  );
}
