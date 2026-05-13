// copyToClipboard copies text via navigator.clipboard when available
// (secure contexts — HTTPS, or localhost during dev) and falls back
// to the legacy document.execCommand("copy") path otherwise.
//
// The fallback matters because Mender Control is routinely run on
// the LAN over plain HTTP for developer demos (see
// MENDER_CONTROL_COOKIE_SECURE=false in docs/PROGRESS.md); on a
// non-secure origin navigator.clipboard is undefined and the
// async writeText() rejects, breaking every Copy button that
// reaches for it directly.
//
// Throws on any failure; callers translate the error into a
// user-visible "Could not copy" message.
export async function copyToClipboard(text: string): Promise<void> {
  if (window.isSecureContext && navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(text);
    return;
  }
  // Offscreen <textarea> + execCommand. Deprecated by spec, still
  // implemented by every browser we care about. The element is
  // positioned fixed and shoved offscreen rather than display:none
  // because hidden elements can't be selected.
  const ta = document.createElement("textarea");
  ta.value = text;
  ta.setAttribute("readonly", "");
  ta.style.position = "fixed";
  ta.style.left = "-9999px";
  ta.style.top = "0";
  document.body.appendChild(ta);
  try {
    ta.select();
    ta.setSelectionRange(0, text.length);
    const ok = document.execCommand("copy");
    if (!ok) {
      throw new Error("clipboard copy refused by the browser");
    }
  } finally {
    document.body.removeChild(ta);
  }
}
