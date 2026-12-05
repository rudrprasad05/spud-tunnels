<script lang="ts">let { label, value, detail }: { label: string; value: string; detail: string } = $props();</script>
<div class="panel metric-card"><span class="card-label">{label}</span><strong>{value}</strong><small>{detail}</small></div>
