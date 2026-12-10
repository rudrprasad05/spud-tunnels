import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { QRCodeSVG } from "qrcode.react";
import { Copy, Download } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/input";
import { Brand } from "@/components/kana/brand";
import { DummyBanner } from "@/components/kana/dummy";
import { signIn } from "@/lib/auth";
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
        <div className="mt-5 flex flex-col gap-4">
          <DummyBanner>sign-in doesn't gate the app yet</DummyBanner>
          {children}
        </div>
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
  const [step, setStep] = useState<"password" | "totp" | "recovery">("password");
  const [code, setCode] = useState("");
  const [recovery, setRecovery] = useState("");
  const [params] = useSearchParams();
  const nav = useNavigate();
  const next = params.get("next");
  const dest = next && next.startsWith("/") && !next.startsWith("//") ? next : "/";
  const finish = useCallback(async () => {
    await signIn();
    nav(dest, { replace: true });
  }, [nav, dest]);
  useEffect(() => {
    if (step === "totp" && code.length === 6) void finish();
  }, [code, step, finish]);

  if (step === "password")
    return (
      <AuthShell title="Sign in" description="Owner access to this Spudshell network">
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            setStep("totp");
          }}
        >
          <div className="grid gap-1.5">
            <Label htmlFor="pw">Password</Label>
            <Input id="pw" type="password" autoComplete="current-password" autoFocus required />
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
        description="Enter one of the codes you saved when you set up two-step sign-in."
      >
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            void finish();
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
          <Button type="submit" className="w-full">
            Sign in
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
      <CodeInput value={code} onChange={setCode} />
      <Button className="w-full" disabled={code.length !== 6} onClick={() => void finish()}>
        Verify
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

// Documentation-style placeholder values: not a real secret.
const SAMPLE_SECRET = "JBSWY3DPEHPK3PXP";
const SAMPLE_CODES = [
  "a1b2-c3d4",
  "e5f6-a7b8",
  "c9d0-e1f2",
  "a3b4-c5d6",
  "e7f8-a9b0",
  "c1d2-e3f4",
  "a5b6-c7d8",
  "e9f0-a1b2",
];

export function EnrollTotpPage() {
  const [code, setCode] = useState("");
  const [done, setDone] = useState(false);
  return (
    <AuthShell
      title="Set up two-step sign-in"
      description="Scan the QR code with an authenticator app, then confirm a code."
    >
      {!done ? (
        <>
          <div className="mx-auto rounded-md border bg-white p-3">
            <QRCodeSVG
              value={`otpauth://totp/Spudshell:owner?secret=${SAMPLE_SECRET}&issuer=Spudshell`}
              size={160}
              title="Authenticator QR code (sample)"
            />
          </div>
          <div className="text-center text-[13px] text-muted-foreground">
            Or enter this key: <span className="figures break-all text-foreground">{SAMPLE_SECRET}</span>
          </div>
          <CodeInput value={code} onChange={setCode} label="Confirmation code" />
          <Button disabled={code.length !== 6} onClick={() => setDone(true)}>
            Confirm
          </Button>
        </>
      ) : (
        <>
          <p className="text-[13px]">Save these recovery codes now. They are shown once.</p>
          <ul className="figures grid grid-cols-2 gap-2 rounded-md bg-muted p-3 text-[13px]">
            {SAMPLE_CODES.map((c) => (
              <li key={c}>{c}</li>
            ))}
          </ul>
          <div className="flex gap-2">
            <Button
              variant="outline"
              className="flex-1"
              onClick={() => {
                void navigator.clipboard?.writeText(SAMPLE_CODES.join("\n"));
                toast.success("Recovery codes copied");
              }}
            >
              <Copy /> Copy
            </Button>
            <Button
              variant="outline"
              className="flex-1"
              onClick={() => {
                const a = document.createElement("a");
                a.href = URL.createObjectURL(new Blob([SAMPLE_CODES.join("\n")], { type: "text/plain" }));
                a.download = "spudshell-recovery-codes.txt";
                a.click();
                URL.revokeObjectURL(a.href);
              }}
            >
              <Download /> Download
            </Button>
          </div>
          <Button asChild>
            <Link to="/">Done</Link>
          </Button>
        </>
      )}
    </AuthShell>
  );
}
