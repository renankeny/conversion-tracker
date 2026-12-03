<template>
  <div v-if="hasAnyMetric" class="telemetry-strip">
    <div class="metric-tile">
      <span class="metric-label">Economizadas (0 tokens)</span>
      <strong class="metric-value text-success">{{ formatInt(stats.totalSkippedChats) }}</strong>
      <span class="metric-sub">Último ciclo: {{ formatInt(stats.skipped) }} puladas</span>
    </div>

    <div class="metric-tile">
      <span class="metric-label">Tokens no último ciclo</span>
      <strong class="metric-value">{{ formatInt(lastTotalTokens) }}</strong>
      <span class="metric-sub">
        {{ formatInt(stats.promptTokens) }} entrada · {{ formatInt(stats.completionTokens) }} saída
      </span>
    </div>

    <div class="metric-tile">
      <span class="metric-label">Tokens acumulados</span>
      <strong class="metric-value">{{ formatInt(allTimeTotalTokens) }}</strong>
      <span class="metric-sub">
        {{ formatInt(stats.totalPromptTokens) }} entrada · {{ formatInt(stats.totalCompletionTokens) }} saída
      </span>
    </div>

    <div class="metric-tile">
      <span class="metric-label">Prompt Cache OpenAI</span>
      <strong class="metric-value text-brand">{{ cacheHitPct }}%</strong>
      <span class="metric-sub">{{ formatInt(stats.totalCachedTokens) }} tokens em cache</span>
    </div>
  </div>
</template>

<script setup lang="ts">
const props = defineProps<{
  stats: {
    analyzed: number
    skipped: number
    promptTokens: number
    cachedTokens: number
    completionTokens: number
    totalPromptTokens: number
    totalCachedTokens: number
    totalCompletionTokens: number
    totalSkippedChats: number
  }
}>()

const lastTotalTokens = computed(() => props.stats.promptTokens + props.stats.completionTokens)
const allTimeTotalTokens = computed(() => props.stats.totalPromptTokens + props.stats.totalCompletionTokens)

const hasAnyMetric = computed(() => (
  allTimeTotalTokens.value > 0 || props.stats.totalSkippedChats > 0 || props.stats.analyzed > 0
))

const cacheHitPct = computed(() => {
  if (props.stats.totalPromptTokens <= 0) return 0
  return Math.round((props.stats.totalCachedTokens / props.stats.totalPromptTokens) * 100)
})

const formatInt = (n: number): string => new Intl.NumberFormat('pt-BR').format(Math.max(0, Math.round(n)))
</script>

<style scoped>
.telemetry-strip { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 0.75rem; margin-bottom: 1rem; }
.metric-tile { background: var(--surface-deep); border: 1px solid var(--border-soft); border-radius: 10px; padding: 0.75rem 0.9rem; display: flex; flex-direction: column; gap: 0.15rem; }
.metric-label { font-size: var(--fs-2xs); font-weight: var(--fw-semibold); color: var(--text-3); text-transform: uppercase; letter-spacing: 0.04em; }
.metric-value { font-family: var(--font-heading); font-size: var(--fs-xl); font-weight: var(--fw-bold); color: var(--text-strong); line-height: 1.2; }
.metric-sub { font-size: var(--fs-2xs); color: var(--text-3); }
.text-success { color: var(--success); }
.text-brand { color: var(--brand); }
@media (max-width: 900px) { .telemetry-strip { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
</style>
