import "server-only";

import { cookies } from "next/headers";

import { bff } from "@/lib/bff";

/**
 * Privacy choices on this browser (NDPA; docs/recommendations.md §6). The API keeps the record
 * of consent (append-only) and drops events without it; these cookies only remember the choice,
 * so the banner isn't shown again, and the random anonymous id events are filed under.
 */
const CHOICES_COOKIE = "ts_privacy";
const ANON_COOKIE = "ts_anon";
const MAX_AGE = 365 * 86_400;

/** Version of the privacy notice the choice was made against. The notice is still a draft. */
export const POLICY_VERSION = "draft-2026-12";

export type Choices = { analytics: boolean; personalisation: boolean };

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** The choices made on this browser, or null when none has been made yet. */
export async function readChoices(): Promise<Choices | null> {
  const raw = (await cookies()).get(CHOICES_COOKIE)?.value;
  const m = raw?.match(/^a([01])p([01])$/);
  return m ? { analytics: m[1] === "1", personalisation: m[2] === "1" } : null;
}

/** The anonymous id, if this browser has one. */
export async function anonymousId(): Promise<string | undefined> {
  const v = (await cookies()).get(ANON_COOKIE)?.value;
  return v && UUID.test(v) ? v : undefined;
}

const options = () => ({
  httpOnly: true,
  secure: bff.config().secure,
  sameSite: "lax" as const,
  path: "/",
  maxAge: MAX_AGE,
});

/** Remembers the choices and makes sure there is an anonymous id (Server Functions only). */
export async function rememberChoices(c: Choices): Promise<string> {
  const store = await cookies();
  let anon = await anonymousId();
  if (!anon) {
    anon = crypto.randomUUID();
    store.set(ANON_COOKIE, anon, options());
  }
  store.set(
    CHOICES_COOKIE,
    `a${c.analytics ? 1 : 0}p${c.personalisation ? 1 : 0}`,
    options(),
  );
  return anon;
}
