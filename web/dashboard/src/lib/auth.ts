/**
 * Authentication state. The agent owns the session (an HttpOnly cookie); the
 * browser only holds the CSRF token in memory. Nothing secret is persisted.
 */
import { useSyncExternalStore } from "react";
import * as api from "@/lib/api";
import type { SessionInfo } from "@/lib/api";

type State = { loaded: boolean; info: SessionInfo | null; unreachable: boolean };
let state: State = { loaded: false, info: null, unreachable: false };
const listeners = new Set<() => void>();
const set = (s: State) => {
  state = s;
  listeners.forEach((l) => l());
};

export const getAuth = () => state;
export const useAuth = () =>
  useSyncExternalStore(
    (cb) => {
      listeners.add(cb);
      return () => listeners.delete(cb);
    },
    () => state,
  );

export async function loadSession(): Promise<State> {
  try {
    set({ loaded: true, info: await api.getSessionInfo(), unreachable: false });
  } catch (e) {
    set({ loaded: true, info: null, unreachable: e instanceof api.ApiError && e.unreachable });
  }
  return state;
}

export async function signIn(password: string, code: string) {
  set({ loaded: true, info: await api.login(password, code), unreachable: false });
}
export async function signOut() {
  try {
    await api.logout();
  } finally {
    await loadSession();
  }
}
// A 401 from any call means the session ended (idle, absolute, or credentials changed elsewhere).
api.setUnauthenticatedHandler(() => {
  if (state.info?.authenticated) set({ ...state, info: { ...state.info, authenticated: false } });
});
export const isAuthenticated = (s: State) => !!s.info?.authenticated;
