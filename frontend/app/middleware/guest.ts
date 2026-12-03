import { useAuthStore } from '~/stores/useAuthStore'
import { resolveSafeRedirect } from '~/utils/cookies'

export default defineNuxtRouteMiddleware((to) => {
  const authStore = useAuthStore()
  const token = useCookie('auth_token')

  if (authStore.token || token.value) {
    return navigateTo(resolveSafeRedirect(to.query.redirect))
  }
})
