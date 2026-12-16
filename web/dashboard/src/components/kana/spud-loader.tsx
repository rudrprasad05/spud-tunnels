import { useState, type CSSProperties, type ReactNode } from "react";
import { cn } from "@/lib/utils";
import { Wordmark } from "@/components/kana/brand";

/*
 * Crisp-themed loaders. Shapes live here; colours and motion live in styles/loaders.css.
 * Every loader draws in a 120x120 viewBox and scales to its box.
 */

const CHIP = "M22 58C20 38 40 24 60 24C82 24 100 38 99 60C98 82 80 97 59 96C38 95 24 80 22 58Z";
const RIDGE = "M34 42Q60 54 88 40M28 60Q60 72 96 58M36 78Q60 88 86 78";
const MINI_CHIP = "M-9 0C-9-6-3-9 2-8C7-7 10-3 9 2C8 7 3 9-2 8C-6 7-9 5-9 0Z";
const POTATO = "M0-30C20-31 34-16 32 4C30 22 16 32-2 31C-20 30-33 18-31-2C-29-20-18-29 0-30Z";

let bagTop = "M28 38L28 30";
for (let x = 28; x < 92; x += 8) bagTop += `L${x + 4} 23L${x + 8} 30`;
bagTop += "L92 38Z";

const PotatoSpots = () => (
  <>
    <circle className="sl-pe" cx="-12" cy="-10" r="2" />
    <circle className="sl-pe" cx="10" cy="-16" r="1.6" />
    <circle className="sl-pe" cx="14" cy="12" r="2.2" />
    <circle className="sl-pe" cx="-8" cy="16" r="1.6" />
  </>
);

const delay = (s: number, extra?: Record<string, string>) => ({ animationDelay: `${s}s`, ...extra }) as CSSProperties;

function BagShake() {
  return (
    <>
      {[-28, 4, 30].map((x, i) => (
        <g key={x} className="sl-a-pop" style={delay(i * 0.45, { "--x": `${x}px` })}>
          <path className="sl-c" d={MINI_CHIP} />
        </g>
      ))}
      <ellipse className="sl-sh" cx="60" cy="106" rx="32" ry="4" />
      <g className="sl-a-bag">
        <path className="sl-td" d={bagTop} />
        <path className="sl-t" d="M28 37H92L96 102Q60 109 24 102Z" />
        <path className="sl-shine" d="M34 46L31 96" />
        <ellipse className="sl-lbl" cx="60" cy="72" rx="22" ry="17" />
        <path className="sl-c" transform="translate(60 65) scale(.85)" d={MINI_CHIP} />
        <text className="sl-bt" x="60" y="85">
          spud
        </text>
      </g>
    </>
  );
}

function SpudWakes() {
  return (
    <>
      <ellipse className="sl-sh" cx="60" cy="107" rx="32" ry="4" />
      <g className="sl-a-br">
        <g className="sl-a-spr">
          <path className="sl-stem" d="M60 27q-1-8 3-13" />
          <ellipse className="sl-leaf" cx="56" cy="13" rx="6" ry="3" transform="rotate(-25 56 13)" />
          <ellipse className="sl-leaf" cx="70" cy="12" rx="6" ry="3" transform="rotate(25 70 12)" />
        </g>
        <g transform="translate(60 65) scale(1.15 1.25)">
          <path className="sl-p" d={POTATO} />
          <PotatoSpots />
        </g>
        <g className="sl-fc sl-a-blink">
          <ellipse className="sl-ew" cx="48" cy="58" rx="7" ry="8" />
          <ellipse className="sl-ew" cx="72" cy="58" rx="7" ry="8" />
          <g className="sl-a-look">
            <circle className="sl-k" cx="48" cy="59" r="3.4" />
            <circle className="sl-k" cx="72" cy="59" r="3.4" />
          </g>
        </g>
        <ellipse className="sl-blush" cx="39" cy="72" rx="5" ry="3" />
        <ellipse className="sl-blush" cx="81" cy="72" rx="5" ry="3" />
        <path className="sl-mouth" d="M54 77q6 5 12 0" />
      </g>
    </>
  );
}

function Spudnik() {
  // Each chip runs x and y on offset ease-in-out loops, which traces an ellipse.
  // The front copy only shows while the chip is on the near side of the planet.
  const chips = (front: boolean) =>
    [0, 0.8, 1.6].map((d) => (
      <g key={d} className="sl-ox" style={delay(-d)}>
        <g className={front ? "sl-of" : "sl-oy"} style={delay(-(d + 0.6))}>
          <g className="sl-o0 sl-a-tw">
            <path className="sl-c" transform="scale(.9)" d={MINI_CHIP} />
          </g>
        </g>
      </g>
    ));
  return (
    <>
      <ellipse className="sl-ring" cx="60" cy="60" rx="50" ry="15" transform="rotate(-16 60 60)" />
      <g transform="translate(60 60) rotate(-16)">{chips(false)}</g>
      <g transform="translate(60 60) scale(.82)">
        <path className="sl-p" d={POTATO} />
        <circle className="sl-k" cx="-8" cy="-4" r="2.6" />
        <circle className="sl-k" cx="9" cy="-4" r="2.6" />
        <path className="sl-mouth" d="M-5 6q5 4 10 0" />
        <ellipse className="sl-blush" cx="-17" cy="4" rx="4" ry="2.5" />
        <ellipse className="sl-blush" cx="18" cy="4" rx="4" ry="2.5" />
      </g>
      <g transform="translate(60 60) rotate(-16)">{chips(true)}</g>
    </>
  );
}

const SPARKS: [number, number, number][] = [
  [44, 82, 0],
  [72, 86, 0.5],
  [84, 80, 0.9],
];
const GRAINS: [number, number][] = [
  [-4, -6],
  [2, 4],
  [-1, -2],
  [4, 10],
  [0, -10],
  [-3, 6],
  [3, -4],
];

function SaltShaker() {
  return (
    <>
      <g transform="translate(60 90) scale(.85 .48) translate(-60 -60)">
        <path className="sl-c" d={CHIP} />
        <path className="sl-r" d={RIDGE} />
      </g>
      {SPARKS.map(([x, y, d]) => (
        <g key={x} transform={`translate(${x} ${y})`}>
          <path
            className="sl-spark sl-fc sl-a-spk"
            style={delay(d)}
            d="M0-5L1.2-1.2L5 0L1.2 1.2L0 5L-1.2 1.2L-5 0L-1.2-1.2Z"
          />
        </g>
      ))}
      {GRAINS.map(([x, dx], i) => (
        <g key={i} transform={`translate(${60 + x} 50)`}>
          <rect
            className="sl-grain sl-a-gr"
            style={delay(i * 0.11, { "--dx": `${dx}px` })}
            x="-1"
            y="-1"
            width="2.4"
            height="2.4"
            rx=".6"
          />
        </g>
      ))}
      <g transform="translate(66 30)">
        <g className="sl-o0 sl-a-shk">
          <g transform="rotate(195)">
            <rect className="sl-shk" x="-11" y="-12" width="22" height="30" rx="7" />
            <rect className="sl-t" x="-11" y="3" width="22" height="5" />
            <path className="sl-cap" d="M-11-5V-12Q0-24 11-12V-5Z" />
            <circle className="sl-hole" cx="-4" cy="-15" r="1.3" />
            <circle className="sl-hole" cx="4" cy="-15" r="1.3" />
            <circle className="sl-hole" cx="0" cy="-19" r="1.3" />
          </g>
        </g>
      </g>
    </>
  );
}

export const SPUD_LOADERS = {
  bag: { label: "Bag shake", message: "Opening the bag", art: BagShake },
  wake: { label: "Spud wakes up", message: "Waking up the spud", art: SpudWakes },
  orbit: { label: "Spudnik", message: "Launching Spudnik", art: Spudnik },
  salt: { label: "Salt shaker", message: "Seasoning generously", art: SaltShaker },
} satisfies Record<string, { label: string; message: string; art: () => ReactNode }>;

export type SpudLoaderVariant = keyof typeof SPUD_LOADERS;
const VARIANTS = Object.keys(SPUD_LOADERS) as SpudLoaderVariant[];

/** Picks one variant at random; stable for the lifetime of the calling component. */
export function useRandomSpudLoader(): SpudLoaderVariant {
  const [v] = useState(() => VARIANTS[Math.floor(Math.random() * VARIANTS.length)]);
  return v;
}

export function SpudLoader({ variant, className }: { variant: SpudLoaderVariant; className?: string }) {
  const Art = SPUD_LOADERS[variant].art;
  return (
    <svg viewBox="0 0 120 120" aria-hidden className={cn("spud-loader size-36 overflow-visible", className)}>
      <Art />
    </svg>
  );
}

/** Full-page splash shown while the app boots: a random crisp loader above the wordmark. */
export function SpudSplash() {
  const variant = useRandomSpudLoader();
  return (
    <div
      role="status"
      aria-label="Loading Spudshell"
      className="flex min-h-dvh flex-col items-center justify-center gap-5 bg-background p-8"
    >
      <SpudLoader variant={variant} className="size-40" />
      <Wordmark className="text-[28px]" />
      <p className="sl-msg text-[13px] text-muted-foreground">{SPUD_LOADERS[variant].message}</p>
    </div>
  );
}
