import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { useBlocker } from "react-router";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";

type Ctx = { setDirty: (key: string, dirty: boolean) => void; isDirty: () => boolean };
const DirtyContext = createContext<Ctx>({ setDirty: () => {}, isDirty: () => false });

/**
 * Kana's `useConfirmDiscard`: anything that has unsaved edits registers via `useDirty`.
 * Router navigation (including the device switcher) is blocked with a confirmation.
 */
export function DirtyGuardProvider({ children }: { children: React.ReactNode }) {
  const keys = useRef(new Set<string>());
  const [dirty, setDirtyState] = useState(false);
  const setDirty = useCallback((key: string, value: boolean) => {
    if (value) keys.current.add(key);
    else keys.current.delete(key);
    setDirtyState(keys.current.size > 0);
  }, []);
  const isDirty = useCallback(() => keys.current.size > 0, []);
  const blocker = useBlocker(
    ({ currentLocation, nextLocation }) =>
      dirty &&
      currentLocation.pathname + currentLocation.search !== nextLocation.pathname + nextLocation.search,
  );

  useEffect(() => {
    if (!dirty) return;
    const h = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", h);
    return () => window.removeEventListener("beforeunload", h);
  }, [dirty]);

  const value = useMemo(() => ({ setDirty, isDirty }), [setDirty, isDirty]);
  return (
    <DirtyContext.Provider value={value}>
      {children}
      <AlertDialog open={blocker.state === "blocked"}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Discard unsaved changes?</AlertDialogTitle>
            <AlertDialogDescription>
              You have edits that haven't been saved. Leaving now will discard them.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel onClick={() => blocker.reset?.()}>Keep editing</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={() => {
                keys.current.clear();
                setDirtyState(false);
                blocker.proceed?.();
              }}
            >
              Discard changes
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </DirtyContext.Provider>
  );
}

/** Register a form/editor as dirty while `dirty` is true. */
export function useDirty(key: string, dirty: boolean) {
  const { setDirty } = useContext(DirtyContext);
  useEffect(() => {
    setDirty(key, dirty);
    return () => setDirty(key, false);
  }, [key, dirty, setDirty]);
}
export const useDirtyState = () => useContext(DirtyContext);
