import { useEffect, useState } from "react";

// useDebouncedValue returns a copy of the input that lags by
// delayMs. Used to keep search inputs from firing a network round-
// trip per keystroke — the user types, we wait for them to settle,
// then propagate the new value to the query layer.
//
// The returned value is the LAST settled input; the caller wires
// it into the query key. Cancelling state is owned internally;
// React-Query already cancels in-flight queries when the key
// changes, so we don't need a separate AbortController.
export function useDebouncedValue<T>(value: T, delayMs = 250): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setDebounced(value), delayMs);
    return () => clearTimeout(t);
  }, [value, delayMs]);
  return debounced;
}
