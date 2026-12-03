import type { AdminUser } from '#shared/types'

export const PERSISTENT_COOKIE_MAX_AGE = 60 * 60 * 24 * 30
export const DEFAULT_SESSION_COOKIE_MAX_AGE = 60 * 60 * 24
export const MAX_USER_COOKIE_BYTES = 3500

export function setBrowserCookie(
  name: string,
  value: string | null | undefined,
  maxAgeSeconds = PERSISTENT_COOKIE_MAX_AGE,
): void {
  if (!import.meta.client) return
  const isHttps = typeof window !== 'undefined' && window.location.protocol === 'https:'
  const secureSuffix = isHttps ? '; Secure' : ''
  if (value === null || value === undefined || value === '') {
    document.cookie = `${name}=; Path=/; Max-Age=-1; SameSite=Lax${secureSuffix}`
    return
  }
  const safeMaxAge = Math.max(60, Math.floor(maxAgeSeconds || PERSISTENT_COOKIE_MAX_AGE))
  document.cookie = `${name}=${encodeURIComponent(value)}; Path=/; Max-Age=${safeMaxAge}; SameSite=Lax${secureSuffix}`
}

// resolveTokenMaxAge extrai o tempo restante de expiração do JWT para sincronizar o cookie com a sessão real.
export function resolveTokenMaxAge(
  token: string | null | undefined,
  fallback = PERSISTENT_COOKIE_MAX_AGE,
): number {
  if (!token) return fallback
  const parts = token.split('.')
  if (parts.length !== 3 || !parts[1]) return fallback
  try {
    const base64 = parts[1].replace(/-/g, '+').replace(/_/g, '/')
    const padded = base64.padEnd(base64.length + ((4 - (base64.length % 4)) % 4), '=')
    const decoded = typeof globalThis.atob === 'function' ? globalThis.atob(padded) : ''
    if (!decoded) return fallback
    const payload = JSON.parse(decoded) as { exp?: number }
    if (typeof payload.exp === 'number' && Number.isFinite(payload.exp)) {
      const remaining = Math.floor(payload.exp - Date.now() / 1000)
      if (remaining > 60) return Math.min(remaining, PERSISTENT_COOKIE_MAX_AGE)
      return 60
    }
  } catch {}
  return fallback
}

// resolveSafeRedirect valida redirecionamentos internos pós-login (bloqueia open redirect e loops em /login ou /setup).
export function resolveSafeRedirect(raw: unknown, fallback = '/'): string {
  const candidate = Array.isArray(raw) ? raw[0] : raw
  if (typeof candidate !== 'string') return fallback
  const trimmed = candidate.trim()
  if (!trimmed.startsWith('/') || trimmed.startsWith('//') || trimmed.includes('\\')) return fallback
  if (trimmed === '/login' || trimmed.startsWith('/login?') || trimmed.startsWith('/login/')) return fallback
  if (trimmed === '/setup' || trimmed.startsWith('/setup?') || trimmed.startsWith('/setup/')) return fallback
  return trimmed
}

export function getBrowserCookie(name: string): string | null {
  if (!import.meta.client || typeof document === 'undefined') return null
  const match = document.cookie.match(new RegExp(`(?:^|;\\s*)${name}=([^;]+)`))
  if (!match || !match[1]) return null
  try {
    return decodeURIComponent(match[1]).trim() || null
  } catch {
    return match[1].trim() || null
  }
}

export function sanitizeUserForStorage(user: AdminUser | null | undefined): AdminUser | null {
  if (!user) return null
  const prefs = user.preferences ? { ...user.preferences } : undefined
  if (prefs && typeof prefs.openai_api_key === 'string') {
    if (prefs.openai_api_key.trim()) {
      prefs.has_openai_key = true
    }
    delete prefs.openai_api_key
  }
  return {
    ...user,
    preferences: prefs,
  }
}

