<template>
  <div class="suspended-shell">
    <div class="suspended-glow" aria-hidden="true" />

    <main class="suspended-card">
      <div class="suspended-brand">
        <BrandLogo size="lg" show-tagline />
      </div>

      <div class="suspended-badge">
        <ShieldBan :size="15" />
        <span>{{ badgeLabel }}</span>
      </div>

      <h1 class="suspended-title">{{ info.title }}</h1>

      <div v-if="info.scope === 'account' && info.account_name" class="suspended-account-pill">
        <Building2 :size="14" />
        <span>{{ info.account_name }}</span>
      </div>

      <p class="suspended-body">{{ info.message }}</p>

      <div v-if="info.reason?.trim()" class="suspended-reason-box">
        <span class="reason-label">Motivo informado</span>
        <p class="reason-text">{{ info.reason }}</p>
      </div>

      <div class="suspended-hint">
        <Info :size="15" class="hint-icon" />
        <span>Entre em contato com o administrador responsável pela sua conta para solicitar a reativação do acesso.</span>
      </div>

      <div v-if="!publicMode" class="suspended-actions">
        <BaseButton
          v-if="otherActiveAccount"
          variant="primary"
          size="md"
          @click="switchToActiveAccount"
        >
          Acessar {{ otherActiveAccount.name }}
        </BaseButton>

        <BaseButton
          v-if="canOpenCompanies"
          variant="outline"
          size="md"
          @click="goToCompanies"
        >
          Gerenciar empresas
        </BaseButton>

        <BaseButton
          v-if="isAuthenticated"
          variant="outline"
          size="md"
          :loading="retrying"
          @click="onRetry"
        >
          <RefreshCw :size="14" />
          <span>Tentar novamente</span>
        </BaseButton>

        <BaseButton
          v-if="isAuthenticated"
          variant="ghost"
          size="md"
          @click="onLogout"
        >
          <LogOut :size="14" class="text-danger" />
          <span class="text-danger">Sair da conta</span>
        </BaseButton>

        <BaseButton
          v-if="!isAuthenticated"
          variant="primary"
          size="md"
          @click="goToLogin"
        >
          Voltar para o login
        </BaseButton>
      </div>
    </main>

    <footer class="suspended-footer">{{ footerText }}</footer>
  </div>
</template>

<script setup lang="ts">
import { Building2, Info, LogOut, RefreshCw, ShieldBan } from 'lucide-vue-next'
import type { AccessSuspendedState } from '#shared/types'
import { useAuthStore } from '~/stores/useAuthStore'
import { useTenantStore } from '~/stores/useTenantStore'

const props = withDefaults(defineProps<{
  info: AccessSuspendedState
  publicMode?: boolean
}>(), {
  publicMode: false,
})

const authStore = useAuthStore()
const tenantStore = useTenantStore()
const { footerText } = useBranding()
const { clearSuspended } = useAccessSuspension()
const retrying = ref(false)

const isAuthenticated = computed(() => authStore.isAuthenticated)
const badgeLabel = computed(() => (props.info.scope === 'user' ? 'Usuário pausado' : 'Empresa pausada'))

const otherActiveAccount = computed(() => {
  if (props.info.scope !== 'account' || !authStore.isAuthenticated) return null
  return tenantStore.accounts.find((a) => a.enabled && String(a.id) !== String(props.info.account_id)) || null
})

const canOpenCompanies = computed(() => (
  props.info.scope === 'account' && authStore.isAuthenticated && authStore.canManageAccounts
))

const switchToActiveAccount = async () => {
  if (!otherActiveAccount.value) return
  clearSuspended()
  tenantStore.switchAccount(otherActiveAccount.value.id)
  await navigateTo('/', { replace: true })
}

const goToCompanies = async () => {
  clearSuspended()
  await navigateTo('/empresas', { replace: true })
}

const onRetry = async () => {
  retrying.value = true
  try {
    clearSuspended()
    await authStore.fetchMe()
    if (import.meta.client) window.location.reload()
  } finally {
    retrying.value = false
  }
}

const onLogout = async () => {
  clearSuspended()
  await authStore.logout()
}

const goToLogin = async () => {
  clearSuspended()
  await navigateTo('/login', { replace: true })
}
</script>

<style scoped>
.suspended-shell { min-height: 100vh; min-height: 100dvh; display: flex; flex-direction: column; align-items: center; justify-content: center; padding: 2rem 1.25rem; background: var(--surface-deep); color: var(--text-1); position: relative; overflow: hidden; }
.suspended-glow { position: absolute; width: 520px; height: 520px; border-radius: 50%; background: radial-gradient(circle, var(--danger-soft) 0%, transparent 70%); top: 50%; left: 50%; transform: translate(-50%, -50%); pointer-events: none; }
.suspended-card { position: relative; z-index: 1; width: 100%; max-width: 500px; background: var(--surface-1); border: 1px solid var(--border); border-radius: 20px; padding: 2.25rem 2rem; text-align: center; box-shadow: var(--shadow-modal); display: flex; flex-direction: column; align-items: center; gap: 1rem; }
.suspended-brand { display: flex; justify-content: center; margin-bottom: 0.25rem; }
.suspended-badge { display: inline-flex; align-items: center; gap: 0.45rem; padding: 0.35rem 0.85rem; border-radius: 999px; background: var(--danger-soft); color: var(--danger); font-size: var(--fs-xs); font-weight: var(--fw-bold); text-transform: uppercase; letter-spacing: 0.05em; }
.suspended-title { font-family: var(--font-heading); font-size: var(--fs-2xl); font-weight: var(--fw-bold); color: var(--text-strong); margin: 0; }
.suspended-account-pill { display: inline-flex; align-items: center; gap: 0.4rem; padding: 0.3rem 0.8rem; border-radius: 999px; background: var(--surface-2); border: 1px solid var(--border-soft); color: var(--text-1); font-size: var(--fs-sm); font-weight: var(--fw-semibold); }
.suspended-body { font-size: var(--fs-base); color: var(--text-2); line-height: 1.6; margin: 0; max-width: 410px; }
.suspended-reason-box { width: 100%; text-align: left; padding: 0.85rem 1rem; border-radius: 12px; background: var(--surface-2); border: 1px solid var(--border-soft); display: flex; flex-direction: column; gap: 0.25rem; }
.reason-label { font-size: var(--fs-xs); font-weight: var(--fw-semibold); color: var(--text-3); text-transform: uppercase; letter-spacing: 0.04em; }
.reason-text { font-size: var(--fs-sm); color: var(--text-1); margin: 0; line-height: 1.5; }
.suspended-hint { width: 100%; display: flex; align-items: flex-start; gap: 0.6rem; text-align: left; padding: 0.85rem 1rem; border-radius: 12px; background: var(--surface-soft); border: 1px solid var(--border-faint); font-size: var(--fs-xs); color: var(--text-2); line-height: 1.5; }
.hint-icon { color: var(--warning); flex-shrink: 0; margin-top: 0.1rem; }
.suspended-actions { width: 100%; display: flex; flex-wrap: wrap; justify-content: center; gap: 0.6rem; margin-top: 0.25rem; }
.suspended-footer { position: relative; z-index: 1; margin-top: 1.5rem; font-size: var(--fs-xs); color: var(--text-3); }
.text-danger { color: var(--danger); }
</style>
