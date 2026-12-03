import type { AccessSuspendedState } from '#shared/types'

export const extractAccessSuspended = (err: unknown): AccessSuspendedState | null => {
  if (!err || typeof err !== 'object') return null
  const data = (err as { data?: unknown }).data
  if (!data || typeof data !== 'object') return null
  const info = (data as { access_suspended?: unknown }).access_suspended
  if (!info || typeof info !== 'object') return null
  const parsed = info as Partial<AccessSuspendedState>
  if (!parsed.active) return null
  return {
    active: true,
    scope: parsed.scope === 'user' ? 'user' : 'account',
    account_id: parsed.account_id,
    account_name: parsed.account_name,
    reason: parsed.reason,
    title: parsed.title || (parsed.scope === 'user' ? 'Usuário sem acesso' : 'Empresa sem acesso'),
    message: parsed.message || 'O acesso foi temporariamente pausado. Entre em contato com o administrador.',
  }
}

export const useAccessSuspension = () => {
  const suspendedState = useState<AccessSuspendedState | null>('access_suspended', () => null)

  const setSuspended = (info: AccessSuspendedState | null) => {
    if (!info || !info.active) {
      suspendedState.value = null
      return
    }
    suspendedState.value = { ...info, active: true }
  }

  const clearSuspended = () => {
    suspendedState.value = null
  }

  return {
    suspendedState,
    setSuspended,
    clearSuspended,
    extractAccessSuspended,
  }
}
