<script lang="ts">
 import { onMount } from 'svelte';
 import { page } from '$app/state';
 import Metric from '$lib/MetricCard.svelte';
 import Info from '$lib/InfoItem.svelte';
 import HistoryChart from '$lib/HistoryChart.svelte';
 import { getJSON, sendJSON, type DeviceTelemetry, type LogEntry, type ManagedDevice, type MetricHistory, type MetricPoint } from '$lib/api';
 import { formatBytes, formatPercent, formatUptime, formatWhen } from '$lib/format';

 let device = $state<ManagedDevice | null>(null);
 let telemetry = $state<DeviceTelemetry | null>(null);
 let history = $state<MetricHistory>({ range: '24h', from: '', to: '', resolution: '', points: [] });
 let logs = $state<LogEntry[]>([]);
 let tab = $state('overview');
 let range = $state('24h');
 let logSource = $state('agent');
 let logSearch = $state('');
 let loading = $state(true);
 let historyLoading = $state(false);
 let error = $state<string | null>(null);
 let actionMessage = $state<string | null>(null);
 let rebooting = $state(false);
 let timer: ReturnType<typeof setInterval>;
 const id = $derived(page.params.deviceId);
 const primaryStorage = $derived(telemetry?.storage.find((volume) => volume.mountPoint === '/') ?? telemetry?.storage[0]);
 const primaryTemperature = $derived(telemetry?.temperatures?.find((sensor) => /cpu|package|core/i.test(sensor.name)) ?? telemetry?.temperatures?.[0]);
 type ChartSeries = { label: string; color: string; unit: string; value: (point: MetricPoint) => number | null };
 const cpuSeries: ChartSeries[] = [{ label: 'Usage', color: '#73d0ff', unit: '%', value: (point: MetricPoint) => point.cpuUsagePercent }, { label: 'Frequency', color: '#b38cff', unit: 'GHz', value: (point: MetricPoint) => point.cpuFrequencyMHz == null ? null : point.cpuFrequencyMHz / 1000 }];
 const memorySeries: ChartSeries[] = [{ label: 'Usage', color: '#70e0a1', unit: '%', value: (point: MetricPoint) => point.memoryUsagePercent }];
 const storageSeries: ChartSeries[] = [{ label: 'Usage', color: '#ffca70', unit: '%', value: (point: MetricPoint) => point.storageUsagePercent }];
 const temperatureSeries: ChartSeries[] = [{ label: 'CPU/package', color: '#ff8c8c', unit: '°C', value: (point: MetricPoint) => point.cpuTemperatureCelsius }];

 async function refresh() {
  try {
   error = null;
   device = await getJSON<ManagedDevice>(fetch, `/api/v1/devices/${id}`);
   telemetry = device.metrics ?? await getJSON<DeviceTelemetry>(fetch, `/api/v1/devices/${id}/metrics`).catch(() => null);
   if (tab === 'logs') await loadLogs();
  } catch (e) {
   error = e instanceof Error ? e.message : 'Device could not be loaded';
  } finally {
   loading = false;
  }
 }
 async function loadHistory() {
  historyLoading = true;
  try { history = await getJSON<MetricHistory>(fetch, `/api/v1/devices/${id}/metrics/history?range=${range}`); }
  catch (e) { actionMessage = e instanceof Error ? e.message : 'Historical telemetry could not be loaded'; }
  finally { historyLoading = false; }
 }
 async function loadLogs() {
  const payload = await getJSON<{ entries: LogEntry[] }>(fetch, `/api/v1/devices/${id}/logs?source=${encodeURIComponent(logSource)}&limit=200&search=${encodeURIComponent(logSearch)}`);
  logs = payload.entries;
 }
 async function reboot() {
  rebooting = true; actionMessage = null;
  try { const result = await sendJSON<{ status: string; message: string }>(fetch, `/api/v1/devices/${id}/actions/reboot`, 'POST', { action: 'reboot' }); actionMessage = result.message; }
  catch (e) { actionMessage = e instanceof Error ? e.message : 'Reboot request could not be delivered'; }
  finally { rebooting = false; }
 }
 async function confirmReboot() {
  if (device && window.confirm(`Reboot ${device.name}? This will temporarily disconnect the device and its services.`)) await reboot();
 }
 onMount(() => { refresh(); timer = setInterval(refresh, 15000); return () => clearInterval(timer); });
 $effect(() => { if (tab === 'overview') loadHistory(); });
 $effect(() => { if (tab === 'logs') loadLogs().catch((e) => { actionMessage = e instanceof Error ? e.message : 'Logs could not be loaded'; }); });
</script>

<svelte:head><title>{device?.name ?? 'Device'} · Spudshell</title></svelte:head>
{#if loading}
 <section class="panel loading"><span class="spinner"></span>Loading device…</section>
{:else if error}
 <section class="panel error-panel"><div><p class="eyebrow">Device unavailable</p><h2>{error}</h2><p>The device may be offline, or you may not have permission to manage it.</p></div><button onclick={refresh}>Retry</button></section>
{:else if device}
 <header class="device-hero"><div><a class="back-link" href="/management/devices">← Devices</a><div class="hero-title"><div><p class="eyebrow">Device management</p><h1>{device.name}</h1><p class="lede">{device.os ?? 'Operating system unavailable'}{device.hostname ? ` · ${device.hostname}` : ''}</p></div><span class={`badge large ${device.status}`}>{device.status}</span></div><p class="device-address">{device.overlayIp ?? 'No overlay address'}{device.lanIps.length ? ` · ${device.lanIps.join(', ')}` : ''}</p><p class="muted">Last seen {formatWhen(device.lastSeenAt)} · uptime {formatUptime(telemetry?.uptimeSeconds ?? device.uptimeSeconds)}</p></div><button class="danger" onclick={confirmReboot} disabled={rebooting || device.status === 'offline'}>{rebooting ? 'Requesting…' : 'Reboot device'}</button></header>
 {#if actionMessage}<section class="notice">{actionMessage}</section>{/if}
 <nav class="tabs" aria-label="Device sections"><button class:active={tab === 'overview'} onclick={() => tab = 'overview'}>Overview</button><button class:active={tab === 'system'} onclick={() => tab = 'system'}>System</button><button class:active={tab === 'storage'} onclick={() => tab = 'storage'}>Storage</button><button class:active={tab === 'network'} onclick={() => tab = 'network'}>Network</button><button class:active={tab === 'logs'} onclick={() => tab = 'logs'}>Logs</button></nav>
 {#if tab === 'overview'}
  <section class="metric-grid"><Metric label="CPU" value={formatPercent(telemetry?.cpu.usagePercent)} detail={telemetry?.cpu.currentFrequencyMHz ? `${(telemetry.cpu.currentFrequencyMHz / 1000).toFixed(2)} GHz` : telemetry?.cpu.model ?? 'Frequency unavailable'} /><Metric label="Memory" value={telemetry ? `${formatBytes(telemetry.memory.usedBytes)} / ${formatBytes(telemetry.memory.totalBytes)}` : 'Unavailable'} detail={telemetry ? formatPercent(telemetry.memory.usagePercent) : 'Unavailable'} /><Metric label="Storage" value={primaryStorage ? `${formatBytes(primaryStorage.usedBytes)} / ${formatBytes(primaryStorage.totalBytes)}` : 'Unavailable'} detail={primaryStorage ? formatPercent(primaryStorage.usagePercent) : 'Unavailable'} /><Metric label="Temperature" value={primaryTemperature ? `${primaryTemperature.valueCelsius.toFixed(1)}°C` : 'Unavailable'} detail={primaryTemperature?.name ?? 'No temperature sensor reported'} /></section>
  <div class="history-toolbar"><div><h2>Historical telemetry</h2><p class="muted">Measurements reported by the agent and stored by the control plane.</p></div><div class="range-selector" aria-label="History range">{#each ['1h', '6h', '24h', '7d', '30d'] as option}<button class:active={range === option} onclick={() => range = option}>{option.toUpperCase()}</button>{/each}</div></div>
  {#if historyLoading}<section class="panel loading"><span class="spinner"></span>Loading history…</section>{:else}<div class="chart-grid"><HistoryChart title="CPU" points={history.points} series={cpuSeries} /><HistoryChart title="Memory" points={history.points} series={memorySeries} /><HistoryChart title="Storage" points={history.points} series={storageSeries} /><HistoryChart title="Temperature" points={history.points} series={temperatureSeries} /></div>{/if}
  <section class="panel info-grid"><Info label="Hostname" value={telemetry?.hostname ?? device.hostname} /><Info label="OS version" value={telemetry?.osVersion ?? device.osVersion ?? 'Unavailable'} /><Info label="Kernel" value={telemetry?.kernel ?? device.kernel ?? 'Unavailable'} /><Info label="Architecture" value={telemetry?.architecture ?? device.architecture ?? 'Unavailable'} /><Info label="Agent version" value={telemetry?.agentVersion ?? device.agentVersion ?? 'Unavailable'} /><Info label="Boot time" value={telemetry?.bootTime ? new Date(telemetry.bootTime).toLocaleString() : 'Unavailable'} /></section>
  <section class="panel sensor-summary"><div><h2>Temperatures</h2>{#if telemetry?.temperatures?.length}{#each telemetry.temperatures as sensor}<span>{sensor.name}: {sensor.valueCelsius.toFixed(1)}°C</span>{/each}{:else}<p class="muted">No temperature sensors reported.</p>{/if}</div><div><h2>Fans</h2>{#if telemetry?.fans?.length}{#each telemetry.fans as fan}<span>{fan.name}: {fan.rpm.toFixed(0)} RPM</span>{/each}{:else}<p class="muted">Fan telemetry unavailable.</p>{/if}</div></section>
 {:else if tab === 'system'}
  <section class="panel info-grid"><Info label="Hostname" value={telemetry?.hostname ?? device.hostname} /><Info label="Operating system" value={telemetry?.os ?? device.os ?? 'Unavailable'} /><Info label="OS version" value={telemetry?.osVersion ?? device.osVersion ?? 'Unavailable'} /><Info label="Kernel" value={telemetry?.kernel ?? device.kernel ?? 'Unavailable'} /><Info label="Architecture" value={telemetry?.architecture ?? device.architecture ?? 'Unavailable'} /><Info label="Agent version" value={telemetry?.agentVersion ?? device.agentVersion ?? 'Unavailable'} /><Info label="Uptime" value={formatUptime(telemetry?.uptimeSeconds ?? device.uptimeSeconds)} /><Info label="Boot time" value={telemetry?.bootTime ? new Date(telemetry.bootTime).toLocaleString() : 'Unavailable'} /><Info label="Last seen" value={formatWhen(device.lastSeenAt)} /></section>
 {:else if tab === 'storage'}
  <section class="panel"><h2>Filesystems</h2>{#if telemetry?.storage?.length}<div class="stack-list">{#each telemetry.storage as volume}<div class="list-row"><div><strong>{volume.mountPoint}</strong><small>{volume.device ?? 'Unknown device'} · {volume.filesystem ?? 'Unknown filesystem'}</small></div><span>{formatBytes(volume.usedBytes)} / {formatBytes(volume.totalBytes)} · {formatPercent(volume.usagePercent)}</span></div>{/each}</div>{:else}<p class="muted">Storage telemetry unavailable.</p>{/if}</section>
 {:else if tab === 'network'}
  <section class="panel"><h2>Interfaces</h2>{#if telemetry?.network?.length}<div class="stack-list">{#each telemetry.network as iface}<div class="list-row"><div><strong>{iface.name} <span class="inline-status">{iface.state}</span></strong><small>{iface.addresses.join(', ') || 'No addresses'}{iface.mac ? ` · ${iface.mac}` : ''}</small></div><span>↓ {formatBytes(iface.receivedBytes)} · ↑ {formatBytes(iface.transmittedBytes)}</span></div>{/each}</div>{:else}<p class="muted">Network telemetry unavailable.</p>{/if}</section>
 {:else}
  <section class="panel logs-panel"><div class="log-toolbar"><select bind:value={logSource} aria-label="Log source"><option value="agent">Spud agent</option><option value="system">System</option></select><input bind:value={logSearch} placeholder="Search logs…" aria-label="Search logs" /><button onclick={() => loadLogs()}>Refresh</button></div><div class="log-view">{#if logs.length}{#each logs as entry}<div class="log-line"><time>{new Date(entry.timestamp).toLocaleTimeString()}</time><span class={`log-level ${entry.level}`}>{entry.level || 'log'}</span><span class="log-source">{entry.source}</span><span>{entry.message}</span></div>{/each}{:else}<p class="muted">No logs available for this source.</p>{/if}</div></section>
 {/if}
{/if}
