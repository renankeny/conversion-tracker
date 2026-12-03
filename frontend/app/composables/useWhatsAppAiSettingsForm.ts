import type { AILearnedRule } from '#shared/types'
import { useTenantStore } from '~/stores/useTenantStore'
import { formatDateTimeSP } from '~/utils/formatDate'
import { errorMessage } from '~/utils/errorMessage'

export const useWhatsAppAiSettingsForm = () => {
  const api = useAPI()
  const wa = useWhatsApp()
  const { hasOpenAiKey } = useAuth()
  const tenantStore = useTenantStore()
  const toast = useToast()

  const loading = ref(true)
  const saving = ref(false)
  const runningNow = ref(false)
  const defaultPrompt = ref('')
  const serverHasKey = ref(false)
  const lastRunAt = ref<string | null>(null)
  const lastError = ref('')
  const lastStats = reactive({
    analyzed: 0,
    qualified: 0,
    sales: 0,
    skipped: 0,
    promptTokens: 0,
    cachedTokens: 0,
    completionTokens: 0,
    totalPromptTokens: 0,
    totalCachedTokens: 0,
    totalCompletionTokens: 0,
    totalSkippedChats: 0,
  })
  const stages = ref<Array<{ id: number; name: string }>>([])

  const form = reactive({
    enabled: false,
    model: 'gpt-4o-mini',
    interval_minutes: 60,
    debounce_minutes: 15,
    qualified_stage_id: 0 as number,
    sale_stage_id: 0 as number,
    base_prompt: '',
    learned_rules: [] as AILearnedRule[],
  })

  const keyReady = computed(() => Boolean(hasOpenAiKey.value || serverHasKey.value))
  const lastRunLabel = computed(() => (lastRunAt.value ? formatDateTimeSP(lastRunAt.value) : ''))

  const modelOptions = [
    { value: 'gpt-4.1-nano', label: 'GPT-4.1 nano (ultra econômico)' },
    { value: 'gpt-4o-mini', label: 'GPT-4o mini (rápido e econômico)' },
    { value: 'gpt-4.1-mini', label: 'GPT-4.1 mini (equilibrado)' },
    { value: 'gpt-4o', label: 'GPT-4o (alta precisão para comprovantes/PDFs)' },
    { value: 'gpt-4.1', label: 'GPT-4.1 (máxima precisão)' },
  ]

  const intervalOptions = [
    { value: 15, label: 'A cada 15 minutos' },
    { value: 30, label: 'A cada 30 minutos' },
    { value: 60, label: 'A cada 1 hora (Recomendado)' },
    { value: 120, label: 'A cada 2 horas' },
    { value: 240, label: 'A cada 4 horas' },
  ]

  const debounceOptions = [
    { value: 0, label: 'Sem espera (analisar imediatamente)' },
    { value: 10, label: 'Aguardar 10 min de silêncio' },
    { value: 15, label: 'Aguardar 15 min de silêncio (Recomendado)' },
    { value: 30, label: 'Aguardar 30 min de silêncio' },
  ]

  const intervalLabel = computed(() => {
    if (form.interval_minutes === 60) return '1 hora'
    if (form.interval_minutes >= 120) return `${form.interval_minutes / 60} horas`
    return `${form.interval_minutes} minutos`
  })

  const qualStageOptions = computed(() => [
    { value: 0, label: 'Detectar etapa de Qualificado automaticamente' },
    ...stages.value.map((s) => ({ value: s.id, label: s.name })),
  ])
  const saleStageOptions = computed(() => [
    { value: 0, label: 'Detectar etapa de Venda automaticamente' },
    ...stages.value.map((s) => ({ value: s.id, label: s.name })),
  ])

  const loadAll = async () => {
    loading.value = true
    try {
      const [cfg, stRes] = await Promise.all([
        wa.getAISettings(),
        api
          .get<{ stages?: Array<{ id: number; name: string }> } | Array<{ id: number; name: string }>>(
            '/admin/ext-api/crm/stages',
          )
          .catch(() => []),
      ])
      stages.value = Array.isArray(stRes) ? stRes : (stRes?.stages ?? [])
      form.enabled = cfg.enabled
      form.model = cfg.model || 'gpt-4o-mini'
      form.interval_minutes = cfg.interval_minutes || 60
      form.debounce_minutes = cfg.debounce_minutes ?? 15
      form.qualified_stage_id = cfg.qualified_stage_id || 0
      form.sale_stage_id = cfg.sale_stage_id || 0
      form.base_prompt = cfg.base_prompt || cfg.default_prompt || ''
      form.learned_rules = [...(cfg.learned_rules || [])]
      defaultPrompt.value = cfg.default_prompt || cfg.base_prompt || ''
      serverHasKey.value = Boolean(cfg.has_openai_key)
      lastRunAt.value = cfg.last_run_at || null
      lastError.value = cfg.last_error || ''
      lastStats.analyzed = cfg.last_analyzed_count || 0
      lastStats.qualified = cfg.last_qualified_count || 0
      lastStats.sales = cfg.last_sales_count || 0
      lastStats.skipped = cfg.last_skipped_count || 0
      lastStats.promptTokens = cfg.last_prompt_tokens || 0
      lastStats.cachedTokens = cfg.last_cached_tokens || 0
      lastStats.completionTokens = cfg.last_completion_tokens || 0
      lastStats.totalPromptTokens = cfg.total_prompt_tokens || 0
      lastStats.totalCachedTokens = cfg.total_cached_tokens || 0
      lastStats.totalCompletionTokens = cfg.total_completion_tokens || 0
      lastStats.totalSkippedChats = cfg.total_skipped_chats || 0
    } catch (e: unknown) {
      toast.error('Erro ao carregar IA', errorMessage(e, 'Não foi possível buscar as configurações.'))
    } finally {
      loading.value = false
    }
  }

  watch(() => tenantStore.activeAccountId, () => { void loadAll() }, { immediate: true })

  const restoreDefaultPrompt = () => {
    if (defaultPrompt.value) form.base_prompt = defaultPrompt.value
  }

  const persistSettings = async (silentRuleToast = false) => {
    saving.value = true
    try {
      const saved = await wa.updateAISettings({
        enabled: form.enabled,
        model: form.model,
        interval_minutes: form.interval_minutes,
        debounce_minutes: form.debounce_minutes,
        qualified_stage_id: form.qualified_stage_id > 0 ? form.qualified_stage_id : null,
        sale_stage_id: form.sale_stage_id > 0 ? form.sale_stage_id : null,
        base_prompt: form.base_prompt,
        learned_rules: form.learned_rules,
      })
      form.interval_minutes = saved.interval_minutes || form.interval_minutes
      form.debounce_minutes = saved.debounce_minutes ?? form.debounce_minutes
      serverHasKey.value = Boolean(saved.has_openai_key)
      toast.success(
        silentRuleToast ? 'Regras atualizadas' : 'Configurações salvas',
        'As preferências da IA e o intervalo global foram gravados.',
      )
    } catch (e: unknown) {
      toast.error('Erro ao salvar', errorMessage(e, 'Falha ao gravar configurações da IA.'))
    } finally {
      saving.value = false
    }
  }

  const removeRule = (idx: number) => {
    form.learned_rules.splice(idx, 1)
    void persistSettings(true)
  }
  const addRule = (r: AILearnedRule) => {
    form.learned_rules.push(r)
    void persistSettings(true)
  }
  const onSave = () => persistSettings(false)

  const onRunNow = async () => {
    runningNow.value = true
    try {
      const res = await wa.runAINow()
      lastRunAt.value = new Date().toISOString()
      lastError.value = res.last_error || ''
      lastStats.analyzed = res.analyzed_chats || 0
      lastStats.qualified = res.qualifications || 0
      lastStats.sales = res.sales || 0
      lastStats.skipped = res.skipped_prefilter || 0
      lastStats.promptTokens = res.prompt_tokens || 0
      lastStats.cachedTokens = res.cached_tokens || 0
      lastStats.completionTokens = res.completion_tokens || 0
      lastStats.totalPromptTokens += res.prompt_tokens || 0
      lastStats.totalCachedTokens += res.cached_tokens || 0
      lastStats.totalCompletionTokens += res.completion_tokens || 0
      lastStats.totalSkippedChats += res.skipped_prefilter || 0

      if ((res.errors || 0) > 0 && res.last_error) {
        toast.error(
          'Análise com falhas parciais',
          `${res.analyzed_chats} lidas · ${res.errors} erro(s): ${res.last_error}`,
        )
        return
      }
      toast.success(
        'Análise concluída',
        `${res.analyzed_chats} lidas · ${res.skipped_prefilter || 0} economizadas (0 tokens) · ${res.qualifications} qualif. · ${res.sales} vendas.`,
      )
    } catch (e: unknown) {
      const msg = errorMessage(e, 'Configure sua chave da OpenAI na aba Meu Perfil.')
      lastError.value = msg
      toast.error('Não foi possível analisar', msg)
    } finally {
      runningNow.value = false
    }
  }

  return {
    loading, saving, runningNow, form,
    keyReady, lastRunLabel, lastError, lastStats, intervalLabel,
    modelOptions, intervalOptions, debounceOptions, qualStageOptions, saleStageOptions,
    restoreDefaultPrompt, removeRule, addRule, onSave, onRunNow,
  }
}
