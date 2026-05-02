import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

// Sibling to internal/api/url_contract_test.go but for SPA-internal
// drift: NavLink targets in the shells must resolve to a Route path
// registered in App.tsx. The bug that motivated this — slice 8.1's
// /me/listings nav pointing at /me/channel — slipped past the URL
// contract test because that one only checks frontend fetch paths
// against backend chi routes; SPA-internal routing wasn't covered.
//
// Parsing-by-regex assumes the codebase's "<Route path=\"x\" ...>"
// and "{ to: \"/x\", label: \"...\" }" forms. A contributor moving
// to dynamically-built nav or generated routes will need to update
// this test, but that's the right kind of friction to add.

const SRC = resolve(__dirname);

function read(rel: string): string {
  return readFileSync(resolve(SRC, rel), "utf8");
}

// Route paths declared in App.tsx, namespaced under their parent
// element. The shells mount as the children of "/" (admin) and
// "/me" (end-user). Inner Route path="x" composes to "/x" or
// "/me/x"; path="x/:y" composes likewise.
function parseRoutePaths(): Set<string> {
  const src = read("App.tsx");
  const out = new Set<string>(["/"]);

  // Split by top-level Route element groupings — look for the two
  // shell mount points and the inner Route paths between them.
  // Crude but the codebase only has two; if this grows, switch to
  // a parser. A parent <Route path="/"> and <Route path="/me"> wrap
  // their respective children.
  const adminRe = /<Route\s+path="\/"\s+element=\{[\s\S]*?<AppShell[\s\S]*?\}\s*>([\s\S]*?)<\/Route>/;
  const meRe = /<Route\s+path="\/me"\s+element=\{[\s\S]*?<EndUserShell[\s\S]*?\}\s*>([\s\S]*?)<\/Route>/;

  const adminMatch = adminRe.exec(src);
  if (!adminMatch) throw new Error("could not locate admin <Route path=\"/\"> in App.tsx");
  const meMatch = meRe.exec(src);
  if (!meMatch) throw new Error("could not locate end-user <Route path=\"/me\"> in App.tsx");

  const childRe = /<Route\s+path="([^"]+)"/g;
  for (const m of adminMatch[1].matchAll(childRe)) {
    out.add("/" + m[1]);
  }
  for (const m of meMatch[1].matchAll(childRe)) {
    out.add("/me/" + m[1]);
  }

  // <Route index> renders at the parent path; the shells already
  // have "/" and "/me" registered above.
  return out;
}

// NavLink targets from the shells' top-level `sections` data.
// Pull every `{ to: "...", ... }` entry — the codebase doesn't use
// computed nav targets, so the literal capture is enough.
function parseNavTargets(file: string): string[] {
  const src = read(file);
  const out: string[] = [];
  const re = /\bto:\s*"([^"]+)"/g;
  for (const m of src.matchAll(re)) {
    out.push(m[1]);
  }
  return out;
}

describe("SPA route table", () => {
  it("resolves every shell NavLink target to a registered Route", () => {
    const routes = parseRoutePaths();
    const adminTargets = parseNavTargets("pages/AppShell.tsx");
    const endUserTargets = parseNavTargets("pages/EndUserShell.tsx");

    // Sanity: parsing didn't silently return nothing.
    expect(routes.size).toBeGreaterThan(5);
    expect(adminTargets.length).toBeGreaterThan(0);
    expect(endUserTargets.length).toBeGreaterThan(0);

    const unmatched = [...adminTargets, ...endUserTargets].filter(
      (t) => !routes.has(t),
    );
    expect(unmatched).toEqual([]);
  });
});
