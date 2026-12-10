import { useRef, useState } from "react";
import { useNavigate, useSearchParams } from "react-router";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/input";
import { Brand } from "@/components/kana/brand";
import { ErrorBanner } from "@/components/kana/page";
import { ApiError } from "@/lib/api";
import { signIn, useAuth } from "@/lib/auth";
import { cn } from "@/lib/utils";

function AuthShell({
  title,
  description,
  children,
}: {
  title: string;
  description?: string;
  children: React.ReactNode;
}) {
  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-6 bg-background px-4 py-10">
      <Brand />
      <div className="w-full max-w-[400px] rounded-lg border bg-card p-6">
        <h1 className="text-xl">{title}</h1>
        {description ? <p className="mt-1 text-[13px] text-muted-foreground">{description}</p> : null}
        <div className="mt-5 flex flex-col gap-4">{children}</div>
      </div>
    </main>
  );
}

/** Six boxes that accept typing and paste. */
export function CodeInput({
  value,
  onChange,
  label = "Verification code",
}: {
  value: string;
  onChange: (v: string) => void;
  label?: string;
}) {
  const refs = useRef<(HTMLInputElement | null)[]>([]);
  const digits = Array.from({ length: 6 }, (_, i) => value[i] ?? "");
  const setAt = (i: number, raw: string) => {
    const d = raw.replace(/\D/g, "");
    if (!d) {
      onChange(value.slice(0, i) + value.slice(i + 1));
      return;
    }
    const next = (value.slice(0, i) + d + value.slice(i + 1)).slice(0, 6);
    onChange(next);
    refs.current[Math.min(5, i + d.length)]?.focus();
  };
  return (
    <div
      role="group"
      aria-label={label}
      className="flex justify-between gap-2"
      onPaste={(e) => {
        e.preventDefault();
        const d = e.clipboardData.getData("text").replace(/\D/g, "").slice(0, 6);
        onChange(d);
        refs.current[Math.min(5, d.length)]?.focus();
      }}
    >
      {digits.map((d, i) => (
        <input
          key={i}
          ref={(el) => {
            refs.current[i] = el;
          }}
          inputMode="numeric"
          autoComplete={i === 0 ? "one-time-code" : "off"}
          maxLength={6}
          value={d}
          aria-label={`Digit ${i + 1}`}
          className={cn(
            "figures size-12 min-w-0 flex-1 rounded-md border border-input bg-card text-center text-lg",
          )}
          onChange={(e) => setAt(i, e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Backspace" && !d && i > 0) refs.current[i - 1]?.focus();
          }}
        />
      ))}
    </div>
  );
}

export function LoginPage() {
  const auth = useAuth();
  const [step, setStep] = useState<"password" | "totp" | "recovery">("password");
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [recovery, setRecovery] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [params] = useSearchParams();
  const nav = useNavigate();
  const next = params.get("next");
  const dest = next && next.startsWith("/") && !next.startsWith("//") ? next : "/";

  const submit = async (second: string) => {
    setBusy(true);
    setError(null);
    try {
      await signIn(password, second);
      setPassword("");
      nav(dest, { replace: true });
    } catch (e) {
      const err = e as ApiError;
      setCode("");
      setRecovery("");
      setError(err.unreachable ? "Can't reach the Spudshell agent." : err.message);
      // The agent does not say which factor was wrong; start over from the password.
      if (err.status === 401) setStep("password");
    } finally {
      setBusy(false);
    }
  };

  if (auth.loaded && auth.info && !auth.info.initialised)
    return (
      <AuthShell
        title="Set up this device first"
        description="Owner credentials are created on the device itself, not in the browser."
      >
        <p className="text-[13px]">
          Run <code className="figures rounded bg-muted px-1.5 py-0.5">spudshell init</code> on{" "}
          {auth.info.deviceName}. It asks for a password, shows a QR code for your authenticator app, and
          prints recovery codes once. Then reload this page.
        </p>
        <Button variant="outline" onClick={() => window.location.reload()}>
          Reload
        </Button>
      </AuthShell>
    );
  if (auth.loaded && auth.unreachable)
    return (
      <AuthShell title="Can't reach the agent">
        <ErrorBanner
          title="No answer from the Spudshell agent"
          message="Check that it is running and that you are connected to Tailscale."
          onRetry={() => window.location.reload()}
        />
      </AuthShell>
    );

  if (step === "password")
    return (
      <AuthShell title="Sign in" description={`Owner access · ${auth.info?.deviceName ?? "Spudshell"}`}>
        {error ? <ErrorBanner title="Sign-in failed" message={error} /> : null}
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (password) setStep("totp");
          }}
        >
          <div className="grid gap-1.5">
            <Label htmlFor="pw">Password</Label>
            <Input
              id="pw"
              type="password"
              autoComplete="current-password"
              autoFocus
              required
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </div>
          <Button type="submit" className="w-full">
            Continue
          </Button>
        </form>
      </AuthShell>
    );
  if (step === "recovery")
    return (
      <AuthShell
        title="Use a recovery code"
        description="Enter one of the codes saved when this device was set up. Each works once."
      >
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            void submit(recovery.trim());
          }}
        >
          <div className="grid gap-1.5">
            <Label htmlFor="rc">Recovery code</Label>
            <Input
              id="rc"
              className="figures"
              autoComplete="off"
              autoFocus
              value={recovery}
              onChange={(e) => setRecovery(e.target.value)}
              required
            />
          </div>
          <Button type="submit" className="w-full" disabled={busy}>
            {busy ? "Signing in…" : "Sign in"}
          </Button>
          <button
            type="button"
            className="min-h-10 text-[13px] text-primary hover:underline"
            onClick={() => setStep("totp")}
          >
            Use the authenticator code
          </button>
        </form>
      </AuthShell>
    );
  return (
    <AuthShell title="Two-step sign-in" description="Enter the 6-digit code from your authenticator app.">
      <CodeInput
        value={code}
        onChange={(v) => {
          setCode(v);
          if (v.length === 6 && !busy) void submit(v);
        }}
      />
      <Button className="w-full" disabled={code.length !== 6 || busy} onClick={() => void submit(code)}>
        {busy ? "Verifying…" : "Verify"}
      </Button>
      <button
        type="button"
        className="min-h-10 text-[13px] text-primary hover:underline"
        onClick={() => setStep("recovery")}
      >
        Use a recovery code
      </button>
    </AuthShell>
  );
}
