import { Download } from "lucide-react";
import { DevicePage } from "@/components/kana/device-page";
import { QueryBoundary } from "@/components/kana/collection";
import { Panel } from "@/components/kana/page";
import { SpecList } from "@/components/kana/spec";
import { RelTime } from "@/components/kana/time";
import { ToneBadge } from "@/components/kana/status";
import { Button } from "@/components/ui/button";
import { useCurrentDevice } from "@/hooks/use-device";
import { diagnosticsBundleUrl } from "@/lib/api";
import { formatBytes, formatUptime, fromUnix, versionLabel } from "@/lib/format";
import { useAudit, useDiagnostics, useTailscale } from "@/lib/queries";
import { stateTone } from "@/lib/status";

export function DeviceDiagnosticsPage() {
  const { id } = useCurrentDevice();
  const q = useDiagnostics(id);
  const ts = useTailscale(id);
  const audit = useAudit(id);
  return (
    <DevicePage
      actions={
        id ? (
          <Button asChild variant="outline">
            <a href={diagnosticsBundleUrl(id)} download>
              <Download /> Diagnostics bundle
            </a>
          </Button>
        ) : null
      }
    >
      <QueryBoundary query={q} rows={6}>
        {(d) => (
          <div className="grid gap-6 lg:grid-cols-2">
            <Panel title="Agent" description="This device's agent, not the hub you are viewing through">
              <SpecList
                items={[
                  ["Version", versionLabel(d.agent.build.version)],
                  ["Commit", d.agent.build.commit],
                  ["Built", d.agent.build.buildTime],
                  ["Go", d.agent.build.goVersion],
                  ["Agent uptime", formatUptime(d.agent.agentUptimeSeconds)],
                  ["Host uptime", formatUptime(d.agent.hostUptimeSeconds)],
                  [
                    "Schema / API / peer API",
                    `${d.agent.schemaVersion} / v${d.agent.apiVersion} / v${d.agent.peerApiVersion}`,
                  ],
                  ["Device ID", d.device.id],
                  ["Key fingerprint", d.device.fingerprint],
                ]}
              />
            </Panel>
            <Panel title="Privileged helper">
              <p className="text-[13px]">
                <ToneBadge tone={d.helper.available ? "success" : "warning"}>
                  {d.helper.available ? "Running" : "Not running"}
                </ToneBadge>
              </p>
              {d.helper.note ? (
                <p className="mt-2 text-[13px] text-muted-foreground">{d.helper.note}</p>
              ) : null}
            </Panel>
            <Panel title="Certificate" description="What the browser sees on port 7443">
              {d.certificate ? (
                <SpecList
                  items={[
                    ["Source", d.certificate.source],
                    ["Trusted by browsers", d.certificate.trusted ? "Yes" : "No (self-signed)"],
                    [
                      "Expires",
                      d.certificate.notAfter ? <RelTime key="n" value={d.certificate.notAfter} /> : null,
                    ],
                    ["Days left", d.certificate.daysLeft != null ? String(d.certificate.daysLeft) : null],
                  ]}
                />
              ) : (
                <p className="text-[13px] text-muted-foreground">No certificate information.</p>
              )}
            </Panel>
            <Panel
              title="Local storage"
              description={`Retention ${d.retention.days} days · quota ${d.retention.quotaMb} MB`}
            >
              <SpecList
                items={[
                  [
                    "Database",
                    `${formatBytes(d.storage.databaseBytes)} of ${formatBytes(d.storage.quotaBytes)} (${d.storage.percent.toFixed(0)}%)`,
                  ],
                  [
                    "Oldest sample",
                    d.storage.oldestSample ? (
                      <RelTime key="o" value={fromUnix(d.storage.oldestSample)} />
                    ) : (
                      "none"
                    ),
                  ],
                  ["Audit rows (kept)", String(d.storage.auditRows)],
                ]}
              />
            </Panel>
            <Panel title="Collectors" description="Each reports on, off, unsupported or failing">
              <ul className="flex flex-col divide-y text-[13px]">
                {d.collectors.map((c) => (
                  <li key={c.name} className="flex items-center justify-between gap-2 py-1.5">
                    <span>{c.name}</span>
                    <span className="flex items-center gap-2">
                      {c.reason ? (
                        <span
                          className="max-w-[200px] truncate text-xs text-muted-foreground"
                          title={c.reason}
                        >
                          {c.reason}
                        </span>
                      ) : null}
                      <ToneBadge
                        tone={
                          c.state === "supported" ? "success" : c.state === "error" ? "destructive" : "muted"
                        }
                      >
                        {c.state}
                      </ToneBadge>
                    </span>
                  </li>
                ))}
              </ul>
            </Panel>
            <Panel title="Tailscale" description="Transport status from this device">
              {ts.data?.transports.length ? (
                ts.data.transports.map((t) => (
                  <div key={t.kind} className="flex flex-col gap-3">
                    <SpecList
                      items={[
                        ["Running", t.running ? "Yes" : "No"],
                        ["State", t.state],
                        ["DNS name", t.dnsName ?? null],
                        ["Addresses", t.addresses.join(", ") || null],
                        ["Version", t.version ?? null],
                        ["Error", t.error ?? null],
                      ]}
                    />
                  </div>
                ))
              ) : (
                <p className="text-[13px] text-muted-foreground">No transport status yet.</p>
              )}
              <h3 className="mt-4 text-sm">Fleet connections from this device</h3>
              <ul className="mt-1 flex flex-col divide-y text-[13px]">
                {(ts.data?.fleetPeers ?? d.peers).map((p) => (
                  <li key={p.id} className="flex items-center justify-between gap-2 py-1.5">
                    <span>{p.name}</span>
                    <span className="flex items-center gap-2 text-xs text-muted-foreground">
                      {p.path}{" "}
                      <ToneBadge
                        tone={stateTone(
                          p.reachability === "online"
                            ? "ok"
                            : p.reachability === "offline"
                              ? "failed"
                              : "pending",
                        )}
                      >
                        {p.reachability}
                      </ToneBadge>
                    </span>
                  </li>
                ))}
              </ul>
            </Panel>
            <Panel title="Alert delivery">
              <p className="text-[13px]">
                <ToneBadge tone="muted">{d.alertDelivery.state}</ToneBadge> {d.alertDelivery.note}
              </p>
            </Panel>
            <Panel title="Recent agent errors">
              {d.recentErrors.length === 0 ? (
                <p className="text-[13px] text-muted-foreground">
                  None recorded (agent logs are kept only while the Logs source is on).
                </p>
              ) : (
                <ul className="figures flex flex-col gap-1 text-[11px]">
                  {d.recentErrors.map((e) => (
                    <li key={e.ts} className="break-words">
                      {e.timestamp} {e.message}
                    </li>
                  ))}
                </ul>
              )}
            </Panel>
            <Panel
              title="Audit log"
              description="Owner actions on this device, including which hub they came through"
              className="lg:col-span-2"
            >
              {audit.data?.entries.length ? (
                <ul className="flex flex-col divide-y text-[13px]">
                  {audit.data.entries.map((a) => (
                    <li key={a.id} className="grid grid-cols-[130px_1fr_70px] gap-2 py-1.5">
                      <RelTime value={fromUnix(a.time)} />
                      <span className="min-w-0 break-words">
                        <span className="font-semibold">{a.action}</span> {a.subject}{" "}
                        {a.originHub ? (
                          <span className="text-xs text-muted-foreground">via {a.originHub}</span>
                        ) : null}
                        {a.detail ? (
                          <span className="block text-xs text-muted-foreground">{a.detail}</span>
                        ) : null}
                      </span>
                      <ToneBadge tone={a.outcome === "ok" ? "success" : "warning"}>{a.outcome}</ToneBadge>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="text-[13px] text-muted-foreground">No audited actions yet.</p>
              )}
            </Panel>
          </div>
        )}
      </QueryBoundary>
    </DevicePage>
  );
}
