import { computed, onMounted, ref, watch } from 'vue'
import type { Pixel } from '#shared/types'
import { useAuth } from '~/composables/useAuth'
import { useTenantStore } from '~/stores/useTenantStore'
import { errorMessage } from '~/utils/errorMessage'

export interface TrayScriptResponse {
  pixel_id: number
  pixel_name: string
  public_token: string
  loader_snippet: string
  gtm_script: string
  gtm_char_count: number
  gtm_char_limit: number
  api_url: string
  pix_as_pending: boolean
}

export const useTrayIntegration = () => {
  const auth = useAuth()
  const api = useAPI()
  const toast = useToast()
  const tenantStore = useTenantStore()

  const showModal = ref(false)
  const localAccountId = ref('')
  const pixels = ref<Pixel[]>([])
  const loadingPixels = ref(false)
  const selectedPixelId = ref('')
  const scriptData = ref<TrayScriptResponse | null>(null)
  const loadingScript = ref(false)
  const scriptError = ref('')
  const pixAsPending = ref(true)
  const savingPixMode = ref(false)
  const downloadingTemplate = ref(false)
  const copiedKey = ref('')

  const isGlobalTenantMode = computed(() => Boolean(auth.isOwner.value && !tenantStore.activeAccountId))
  const canManagePixels = computed(() => auth.canManagePixels.value)
  const accountOptions = computed(() => tenantStore.accountOptions)

  const effectiveAccountId = computed(() => {
    if (tenantStore.activeAccountId) return String(tenantStore.activeAccountId)
    if (localAccountId.value) return localAccountId.value
    if (tenantStore.accounts[0]?.id) return String(tenantStore.accounts[0].id)
    if (auth.user.value?.account_id) return String(auth.user.value.account_id)
    return ''
  })

  const accountHeaders = computed<Record<string, string>>(() => {
    const headers: Record<string, string> = {}
    if (effectiveAccountId.value) headers['X-Account-ID'] = effectiveAccountId.value
    return headers
  })

  const enabledPixels = computed(() => pixels.value.filter((p) => p.enabled))
  const pixelOptions = computed(() =>
    enabledPixels.value.map((p) => ({
      value: String(p.id),
      label: p.label && p.label !== p.name ? `${p.label} (${p.name})` : p.name,
    })),
  )
  const selectedPixel = computed(() =>
    enabledPixels.value.find((p) => String(p.id) === selectedPixelId.value) || null,
  )

  let pixelsSeq = 0
  let scriptSeq = 0

  const fetchPixels = async () => {
    const seq = ++pixelsSeq
    loadingPixels.value = true
    try {
      const res = await api.get<{ data: Pixel[] }>('/admin/pixels', { headers: accountHeaders.value })
      if (seq !== pixelsSeq) return
      pixels.value = res.data || []
      if (!enabledPixels.value.some((p) => String(p.id) === selectedPixelId.value)) {
        selectedPixelId.value = enabledPixels.value[0] ? String(enabledPixels.value[0].id) : ''
      }
    } catch (err: unknown) {
      if (seq !== pixelsSeq) return
      pixels.value = []
      toast.error('Erro ao carregar pixels', errorMessage(err, 'Falha ao buscar pixels da empresa'))
    } finally {
      if (seq === pixelsSeq) loadingPixels.value = false
    }
  }

  const buildTrayQuery = (pixelId: number) =>
    new URLSearchParams({ pixel: String(pixelId), pix_pending: pixAsPending.value ? '1' : '0' }).toString()

  const fetchTrayScript = async () => {
    if (!showModal.value || !selectedPixel.value) {
      scriptData.value = null
      scriptError.value = ''
      return
    }
    const seq = ++scriptSeq
    loadingScript.value = true
    scriptError.value = ''
    try {
      const res = await api.get<TrayScriptResponse>(
        `/admin/integrations/tray/script?${buildTrayQuery(selectedPixel.value.id)}`,
        { headers: accountHeaders.value },
      )
      if (seq !== scriptSeq) return
      scriptData.value = res
    } catch (err: unknown) {
      if (seq !== scriptSeq) return
      scriptData.value = null
      scriptError.value = errorMessage(err, 'Não foi possível gerar os scripts da Tray')
    } finally {
      if (seq === scriptSeq) loadingScript.value = false
    }
  }

  const openModal = async () => {
    showModal.value = true
    if (!pixels.value.length && !loadingPixels.value) await fetchPixels()
    if (selectedPixel.value) {
      pixAsPending.value = selectedPixel.value.tracker_config?.tray_pix_as_pending !== false
      await fetchTrayScript()
    }
  }

  const togglePixAsPending = async (next: boolean) => {
    pixAsPending.value = next
    const px = selectedPixel.value
    if (!px) return
    if (canManagePixels.value) {
      savingPixMode.value = true
      try {
        const updated = await api.put<Pixel>(
          `/admin/pixels/${px.id}`,
          { tracker_config: { ...px.tracker_config, tray_pix_as_pending: next } },
          { headers: accountHeaders.value },
        )
        pixels.value = pixels.value.map((item) => (item.id === updated.id ? updated : item))
        toast.success(
          'Configuração salva',
          next
            ? 'Pix e Boleto gerados serão enviados como Pendentes (AddPaymentInfo).'
            : 'Pix e Boleto gerados dispararão Purchase imediatamente.',
        )
      } catch (err: unknown) {
        toast.error('Erro ao salvar preferência', errorMessage(err, 'Falha ao atualizar o pixel'))
      } finally {
        savingPixMode.value = false
      }
    }
    await fetchTrayScript()
  }

  const copyText = async (text: string, key: string) => {
    if (!text) return
    try {
      await navigator.clipboard.writeText(text)
      copiedKey.value = key
      setTimeout(() => { if (copiedKey.value === key) copiedKey.value = '' }, 2000)
    } catch {
      toast.error('Falha ao copiar', 'Não foi possível acessar a área de transferência')
    }
  }

  const downloadGtmTemplate = async () => {
    const px = selectedPixel.value
    if (!px) return
    downloadingTemplate.value = true
    try {
      const container = await api.get<Record<string, unknown>>(
        `/admin/integrations/tray/gtm-template?${buildTrayQuery(px.id)}`,
        { headers: accountHeaders.value },
      )
      const url = URL.createObjectURL(new Blob([JSON.stringify(container, null, 2)], { type: 'application/json' }))
      const link = document.createElement('a')
      link.href = url
      link.download = `gtm-tray-${px.name}.json`
      document.body.appendChild(link)
      link.click()
      document.body.removeChild(link)
      URL.revokeObjectURL(url)
      toast.success('Template GTM baixado', 'Importe o arquivo no seu GTM usando a opção Mesclar.')
    } catch (err: unknown) {
      toast.error('Erro ao baixar template', errorMessage(err, 'Falha ao gerar container GTM'))
    } finally {
      downloadingTemplate.value = false
    }
  }

  watch(selectedPixel, (px) => {
    if (!px) { scriptData.value = null; return }
    pixAsPending.value = px.tracker_config?.tray_pix_as_pending !== false
    if (showModal.value) void fetchTrayScript()
  })

  watch(() => tenantStore.switchVersion, () => {
    showModal.value = false
    selectedPixelId.value = ''
    scriptData.value = null
    void fetchPixels()
  })

  watch(effectiveAccountId, (next, prev) => {
    if (!next || next === prev) return
    selectedPixelId.value = ''
    scriptData.value = null
    void fetchPixels()
  })

  onMounted(async () => {
    if (auth.canManageAccounts.value) await tenantStore.fetchAccounts()
    if (!tenantStore.activeAccountId && tenantStore.accounts[0]?.id) {
      localAccountId.value = String(tenantStore.accounts[0].id)
    }
    await fetchPixels()
  })

  return {
    showModal, isGlobalTenantMode, canManagePixels, accountOptions, localAccountId,
    pixelOptions, selectedPixelId, selectedPixel, loadingPixels, scriptData,
    loadingScript, scriptError, pixAsPending, savingPixMode, downloadingTemplate,
    copiedKey, openModal, fetchTrayScript, togglePixAsPending, copyText, downloadGtmTemplate,
  }
}
