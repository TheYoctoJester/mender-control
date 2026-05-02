import { forwardRef, useState } from "react";
import type { InputHTMLAttributes } from "react";
import { Input } from "./Input";

// PasswordInput wraps Input with a show/hide toggle. Used for the
// admin reset-password dialog, the user-create initial-password
// field, and the login form. The toggle exists primarily so the
// admin can verify they didn't paste a string with trailing
// whitespace (or fat-finger a long password) before submitting,
// since the form clears the field after success and there's no
// readback otherwise.
type Props = Omit<InputHTMLAttributes<HTMLInputElement>, "type">;

export const PasswordInput = forwardRef<HTMLInputElement, Props>(
  function PasswordInput({ className, ...rest }, ref) {
    const [visible, setVisible] = useState(false);
    return (
      <div className="relative">
        <Input
          ref={ref}
          type={visible ? "text" : "password"}
          // Pad the right edge so the toggle button doesn't sit on
          // top of the typed characters.
          className={"pr-16 " + (className ?? "")}
          {...rest}
        />
        <button
          type="button"
          onClick={() => setVisible((v) => !v)}
          className="absolute right-2 top-1/2 -translate-y-1/2 rounded px-2 py-0.5 text-xs font-medium text-slate-500 hover:text-slate-700 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-400 dark:text-slate-400 dark:hover:text-slate-200"
          aria-label={visible ? "Hide password" : "Show password"}
        >
          {visible ? "Hide" : "Show"}
        </button>
      </div>
    );
  },
);
