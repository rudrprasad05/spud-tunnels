/**
 * All authentication-state logic lives here. The session API does not exist yet, so
 * nothing is gated. When it ships, set GATING_ENABLED and implement `fetchSession`;
 * pages and routes do not change. No tokens or secrets are ever stored in the browser.
 */
import { useSyncExternalStore } from "react";

export const GATING_ENABLED = false;

export type Session = { authenticated: boolean; role: "owner" };
let session: Session = { authenticated: !GATING_ENABLED, role: "owner" };
const listeners = new Set<() => void>();

export const getSession = () => session;
export function subscribeSession(fn: () => void) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}
function set(next: Session) {
  session = next;
  listeners.forEach((l) => l());
}
export const useSession = () => useSyncExternalStore(subscribeSession, getSession);

/** Fixture sign-in: accepts any input. Replace with a real call to the session API. */
export async function signIn(): Promise<void> {
  set({ authenticated: true, role: "owner" });
}
export async function signOut(): Promise<void> {
  set({ authenticated: false, role: "owner" });
}
/** True when the router must redirect to /login. Always false while gating is off. */
export const requiresLogin = (s: Session) => GATING_ENABLED && !s.authenticated;
