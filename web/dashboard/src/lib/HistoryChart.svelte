<script lang="ts">
 import { onDestroy } from 'svelte';
 import { Chart, type ChartConfiguration } from 'chart.js/auto';
 import type { MetricPoint } from '$lib/api';

 type ChartSeries = { label: string; color: string; unit: string; value: (point: MetricPoint) => number | null };
 type Props = { title: string; points: MetricPoint[]; series: ChartSeries[] };
 let { title, points, series }: Props = $props();
 let canvas = $state<HTMLCanvasElement>();
 let chart: Chart | undefined;

 function render() {
  if (!canvas) return;
  chart?.destroy();
  const labels = points.map((point) => new Date(point.timestamp).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }));
  const config: ChartConfiguration = {
   type: 'line',
   data: { labels, datasets: series.map((item) => ({ label: item.label, data: points.map(item.value), borderColor: item.color, backgroundColor: item.color, borderWidth: 2, pointRadius: 0, pointHitRadius: 10, tension: 0.25, spanGaps: true })) },
   options: {
    responsive: true,
    maintainAspectRatio: false,
    interaction: { mode: 'index', intersect: false },
    plugins: { legend: { labels: { color: '#a8b2c4', usePointStyle: true } }, tooltip: { callbacks: { label: (context) => { const item = series[context.datasetIndex]; const value = context.parsed.y; return `${item.label}: ${value == null ? 'Unavailable' : `${value.toFixed(value < 10 ? 2 : 1)} ${item.unit}`}`; } } } },
    scales: { x: { ticks: { color: '#77839a', maxTicksLimit: 8 }, grid: { color: 'rgba(119,131,154,0.12)' } }, y: { beginAtZero: true, ticks: { color: '#77839a', callback: (value) => `${value}` }, grid: { color: 'rgba(119,131,154,0.12)' } } }
   }
  };
  chart = new Chart(canvas, config);
 }

 $effect(() => { points; series; render(); });
 onDestroy(() => chart?.destroy());
</script>

<section class="panel chart-panel">
 <div class="chart-heading"><h2>{title}</h2>{#if points.length}<span class="muted">{points.length} samples</span>{/if}</div>
 {#if points.length}<div class="chart-wrap"><canvas bind:this={canvas} aria-label={title}></canvas></div>{:else}<div class="chart-empty">No historical telemetry yet. Data will appear after this device begins reporting metrics.</div>{/if}
</section>
