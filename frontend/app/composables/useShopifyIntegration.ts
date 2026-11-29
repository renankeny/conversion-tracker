import { computed, onMounted, ref, watch } from 'vue'
import type { Pixel } from '#shared/types'
import { useAuth } from '~/composables/useAuth'
import { useTenantStore } from '~/stores/useTenantStore'
import { errorMessage } from '~/utils/errorMessage'

export interface ShopifyScriptResponse {
  pixel_id: number
  pixel_name: string
  public_token: string
  account_id: number
  custom_pixel_code: string
  webhook_url: string
  api_url: string
  pix_as_pending: boolean
}

interface PlatformTokenMeta {
  has_token: boolean
  masked_token: string
}

export const useShopifyIntegration = () => {
  const auth = useAuth()
  const api = useAPI()
  const toast = useToast()
  const tenantStore = useTenantStore()

  const showModal = ref(false)
  const step = ref<1 | 2>(1)
  const localAccountId = ref('')
  const pixels = ref<Pixel[]>([])
  const loadingPixels = ref(false)
  const selectedPixelId = ref('')
  const scriptData = ref<ShopifyScriptResponse | null>(null)
  const loadingScript = ref(false)
  const scriptError = ref('')
  const pixAsPending = ref(true)
  const savingPixMode = ref(false)
  const copiedKey = ref('')

  const hasWebhookSecret = ref(false)
  const maskedSecret = ref('')
  const secretInput = ref('')
  const savingSecret = ref(false)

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

  const fetchWebhookSecret = async () => {
    if (!effectiveAccountId.value) {
      hasWebhookSecret.value = false
      maskedSecret.value = ''
      return
    }
    try {
      const res = await api.get<PlatformTokenMeta>(
        `/admin/integrations/platforms/tokens/shopify?account_id=${encodeURIComponent(effectiveAccountId.value)}`,
        { headers: accountHeaders.value },
      )
      hasWebhookSecret.value = Boolean(res.has_token)
      maskedSecret.value = res.masked_token || ''
    } catch {
      hasWebhookSecret.value = false
      maskedSecret.value = ''
    }
  }

  const fetchScript = async () => {
    if (!showModal.value || !selectedPixel.value) {
      scriptData.value = null
      scriptError.value = ''
      return
    }
    const seq = ++scriptSeq
    loadingScript.value = true
    scriptError.value = ''
    try {
      const q = new URLSearchParams({ pixel: String(selectedPixel.value.id), pix_pending: pixAsPending.value ? '1' : '0' }).toString()
      const res = await api.get<ShopifyScriptResponse>(`/admin/integrations/shopify/script?${q}`, { headers: accountHeaders.value })
      if (seq !== scriptSeq) return
      scriptData.value = res
    } catch (err: unknown) {
      if (seq !== scriptSeq) return
      scriptData.value = null
      scriptError.value = errorMessage(err, 'Não foi possível gerar a configuração da Shopify')
    } finally {
      if (seq === scriptSeq) loadingScript.value = false
    }
  }

  const openModal = async () => {
    step.value = 1
    secretInput.value = ''
    showModal.value = true
    if (!pixels.value.length && !loadingPixels.value) await fetchPixels()
    if (selectedPixel.value) {
      pixAsPending.value = selectedPixel.value.tracker_config?.shopify_pix_as_pending !== false
      await Promise.all([fetchScript(), fetchWebhookSecret()])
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
          { tracker_config: { ...px.tracker_config, shopify_pix_as_pending: next } },
          { headers: accountHeaders.value },
        )
        pixels.value = pixels.value.map((item) => (item.id === updated.id ? updated : item))
        toast.success(
          'Configuração salva',
          next
            ? 'Pix e Boleto gerados ficam pendentes até o pagamento ou aprovação manual.'
            : 'Pix e Boleto gerados dispararão Purchase imediatamente.',
        )
      } catch (err: unknown) {
        toast.error('Erro ao salvar preferência', errorMessage(err, 'Falha ao atualizar o pixel'))
      } finally {
        savingPixMode.value = false
      }
    }
    await fetchScript()
  }

  const saveWebhookSecret = async () => {
    if (!effectiveAccountId.value || !canManagePixels.value) return
    savingSecret.value = true
    try {
      const res = await api.put<PlatformTokenMeta>(
        '/admin/integrations/platforms/tokens/shopify',
        { token_secret: secretInput.value.trim(), account_id: Number(effectiveAccountId.value) },
        { headers: accountHeaders.value },
      )
      hasWebhookSecret.value = Boolean(res.has_token)
      maskedSecret.value = res.masked_token || ''
      secretInput.value = ''
      toast.success(
        res.has_token ? 'Segredo salvo' : 'Segredo removido',
        res.has_token ? 'Assinatura X-Shopify-Hmac-Sha256 ativa para os webhooks.' : 'Validação de segredo removida.',
      )
    } catch (err: unknown) {
      toast.error('Erro ao salvar segredo', errorMessage(err, 'Falha ao salvar segredo da Shopify'))
    } finally {
      savingSecret.value = false
    }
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

  watch(selectedPixel, (px) => {
    if (!px) { scriptData.value = null; return }
    pixAsPending.value = px.tracker_config?.shopify_pix_as_pending !== false
    if (showModal.value) void fetchScript()
  })

  watch(() => tenantStore.switchVersion, () => {
    showModal.value = false
    step.value = 1
    selectedPixelId.value = ''
    scriptData.value = null
    void fetchPixels()
  })

  watch(effectiveAccountId, (next, prev) => {
    if (!next || next === prev) return
    selectedPixelId.value = ''
    scriptData.value = null
    void fetchPixels()
    if (showModal.value) void fetchWebhookSecret()
  })

  onMounted(async () => {
    if (auth.canManageAccounts.value) await tenantStore.fetchAccounts()
    if (!tenantStore.activeAccountId && tenantStore.accounts[0]?.id) {
      localAccountId.value = String(tenantStore.accounts[0].id)
    }
    await fetchPixels()
  })

  return {
    showModal, step, isGlobalTenantMode, canManagePixels, accountOptions, localAccountId,
    pixelOptions, selectedPixelId, loadingPixels, scriptData, loadingScript, scriptError,
    pixAsPending, savingPixMode, copiedKey, hasWebhookSecret, maskedSecret, secretInput,
    savingSecret, openModal, fetchScript, togglePixAsPending, saveWebhookSecret, copyText,
  }
}
