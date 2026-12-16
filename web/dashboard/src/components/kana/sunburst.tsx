import type { StorageNode } from "@/lib/api";
import { formatBytes } from "@/lib/format";

const SIZE = 320;
const C = SIZE / 2;
const INNER = 52;
const RING = 34;

type Arc = { node: StorageNode; from: number; to: number; depth: number };

function arcs(node: StorageNode, from: number, to: number, depth: number, out: Arc[]) {
  let at = from;
  for (const child of node.children ?? []) {
    const span = node.bytes > 0 ? ((to - from) * child.bytes) / node.bytes : 0;
    // Slivers narrower than about a degree can't be seen or clicked.
    if (span >= 0.018) {
      out.push({ node: child, from: at, to: at + span, depth });
      if (depth < 2) arcs(child, at, at + span, depth + 1, out);
    }
    at += span;
  }
  return out;
}

const point = (r: number, a: number) => `${C + r * Math.sin(a)} ${C - r * Math.cos(a)}`;

function sector({ from, to, depth }: Arc) {
  const r0 = INNER + depth * RING;
  const r1 = r0 + RING - 1;
  const end = Math.min(to, from + Math.PI * 2 - 0.001); // a full circle would vanish
  const large = end - from > Math.PI ? 1 : 0;
  return `M ${point(r1, from)} A ${r1} ${r1} 0 ${large} 1 ${point(r1, end)} L ${point(r0, end)} A ${r0} ${r0} 0 ${large} 0 ${point(r0, from)} Z`;
}

const fill = ({ node, from, to, depth }: Arc) =>
  node.other
    ? "var(--color-muted-foreground)"
    : `hsl(${Math.round(((from + to) / 2) * (180 / Math.PI))} 55% ${48 + depth * 10}%)`;

/** Rings of folders around the current one. The list beside it is the accessible view. */
export function Sunburst({
  node,
  onOpen,
  onUp,
}: {
  node: StorageNode;
  onOpen: (path: string) => void;
  onUp?: () => void;
}) {
  return (
    <svg viewBox={`0 0 ${SIZE} ${SIZE}`} className="mx-auto w-full max-w-sm" aria-hidden>
      {arcs(node, 0, Math.PI * 2, 0, []).map((a, i) => {
        const open = a.node.dir && a.node.path ? () => onOpen(a.node.path!) : undefined;
        return (
          <path
            key={a.node.path ?? `other-${i}`}
            d={sector(a)}
            fill={fill(a)}
            stroke="var(--color-card)"
            className={open ? "cursor-pointer hover:opacity-80" : undefined}
            onClick={open}
          >
            <title>{`${a.node.name} · ${formatBytes(a.node.bytes)}`}</title>
          </path>
        );
      })}
      <circle
        cx={C}
        cy={C}
        r={INNER - 2}
        fill="transparent"
        className={onUp ? "cursor-pointer" : undefined}
        onClick={onUp}
      />
      <text x={C} y={C + 5} textAnchor="middle" className="figures fill-foreground text-sm font-semibold">
        {formatBytes(node.bytes)}
      </text>
    </svg>
  );
}
