import { ref, onUnmounted } from 'vue'
import { errorMessage } from '~/utils/errorMessage'
import type { DashboardRefundItem } from '#shared/types'

type RefundsFetcher = (signal?: AbortSignal) => Promise<{ data: DashboardRefundItem[]; total: number }>

function isAbortError(err: unknown): boolean {
  if (!err || typeof err !== 'object') return false
  const e = err as { name?: string; message?: string; cause?: { name?: string } }
  return e.name === 'AbortError' || e.cause?.name === 'AbortError' || Boolean(e.message?.includes('aborted'))
}

export const useDashboardRefundsModal = (fetcher: RefundsFetcher) => {
  const open = ref(false)
  const loading = ref(false)
  const error = ref<string | null>(null)
  const items = ref<DashboardRefundItem[]>([])

  let seq = 0
  let abortCtrl: AbortController | null = null

  const load = async () => {
    abortCtrl?.abort()
    const ac = new AbortController()
    abortCtrl = ac
    const reqSeq = ++seq

    loading.value = true
    error.value = null
    try {
      const res = await fetcher(ac.signal)
      if (reqSeq !== seq || ac.signal.aborted) return
      items.value = res.data || []
    } catch (err: unknown) {
      if (reqSeq !== seq || isAbortError(err)) return
      error.value = errorMessage(err, 'Não foi possível carregar os reembolsos do período.')
    } finally {
      if (reqSeq === seq) loading.value = false
    }
  }

  const openModal = () => {
    open.value = true
    void load()
  }

  onUnmounted(() => {
    abortCtrl?.abort()
  })

  return { open, loading, error, items, openModal, retry: load }
}
