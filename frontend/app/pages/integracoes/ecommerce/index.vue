<template>
  <div class="ecommerce-page">
    <div class="page-header">
      <div class="header-copy">
        <h1 class="page-title">E-commerce</h1>
        <p class="page-subtitle">
          Conecte sua loja virtual para rastrear vitrine, checkout e vendas automaticamente.
        </p>
      </div>

      <BaseButton variant="outline" size="sm" @click="navigateTo('/integracoes/ecommerce/confirmacao-vendas')">
        <template #iconLeft><CheckCircle2 :size="14" /></template>
        Confirmação de Vendas
      </BaseButton>
    </div>

    <div class="platforms-grid">
      <div class="platform-card" role="button" tabindex="0" @click="tray.openModal" @keydown.enter="tray.openModal">
        <div class="platform-header">
          <div class="platform-logo">
            <img src="/img/platforms/tray.png" alt="Tray" loading="lazy" />
          </div>
          <div class="platform-info">
            <span class="platform-name">Tray</span>
            <p class="platform-desc">Vitrine e EasyCheckout integrados via GTM Web.</p>
          </div>
        </div>

        <div class="card-footer">
          <span class="meta-pill">GTM Web</span>
          <BaseButton variant="primary" size="sm" @click.stop="tray.openModal">
            Configurar
          </BaseButton>
        </div>
      </div>

      <div class="platform-card" role="button" tabindex="0" @click="nuvemshop.openModal" @keydown.enter="nuvemshop.openModal">
        <div class="platform-header">
          <div class="platform-logo">
            <img src="/img/platforms/nuvemshop.png" alt="Nuvemshop" loading="lazy" />
          </div>
          <div class="platform-info">
            <span class="platform-name">Nuvemshop</span>
            <p class="platform-desc">Vitrine e checkout integrados com 1 tag HTML via GTM Web.</p>
          </div>
        </div>

        <div class="card-footer">
          <span class="meta-pill">GTM Web</span>
          <BaseButton variant="primary" size="sm" @click.stop="nuvemshop.openModal">
            Configurar
          </BaseButton>
        </div>
      </div>

      <div class="platform-card" role="button" tabindex="0" @click="shopify.openModal" @keydown.enter="shopify.openModal">
        <div class="platform-header">
          <div class="platform-logo">
            <img src="/img/platforms/shopify.png" alt="Shopify" loading="lazy" />
          </div>
          <div class="platform-info">
            <span class="platform-name">Shopify</span>
            <p class="platform-desc">Custom Pixel nos Eventos do cliente e Webhook nativo.</p>
          </div>
        </div>

        <div class="card-footer">
          <span class="meta-pill">Pixel + Webhook</span>
          <BaseButton variant="primary" size="sm" @click.stop="shopify.openModal">
            Configurar
          </BaseButton>
        </div>
      </div>
    </div>

    <TrayIntegrationModal
      v-model="tray.showModal.value"
      v-model:account-id="tray.localAccountId.value"
      v-model:selected-pixel-id="tray.selectedPixelId.value"
      :is-global-tenant-mode="tray.isGlobalTenantMode.value"
      :account-options="tray.accountOptions.value"
      :pixel-options="tray.pixelOptions.value"
      :loading-pixels="tray.loadingPixels.value"
      :script-data="tray.scriptData.value"
      :loading-script="tray.loadingScript.value"
      :script-error="tray.scriptError.value"
      :pix-as-pending="tray.pixAsPending.value"
      :saving-pix-mode="tray.savingPixMode.value"
      :downloading-template="tray.downloadingTemplate.value"
      :copied-key="tray.copiedKey.value"
      @toggle-pix-mode="tray.togglePixAsPending"
      @download-template="tray.downloadGtmTemplate"
      @copy="tray.copyText"
      @retry="tray.fetchTrayScript"
    />

    <NuvemshopIntegrationModal
      v-model="nuvemshop.showModal.value"
      v-model:account-id="nuvemshop.localAccountId.value"
      v-model:selected-pixel-id="nuvemshop.selectedPixelId.value"
      :is-global-tenant-mode="nuvemshop.isGlobalTenantMode.value"
      :account-options="nuvemshop.accountOptions.value"
      :pixel-options="nuvemshop.pixelOptions.value"
      :loading-pixels="nuvemshop.loadingPixels.value"
      :script-data="nuvemshop.scriptData.value"
      :loading-script="nuvemshop.loadingScript.value"
      :script-error="nuvemshop.scriptError.value"
      :pix-as-pending="nuvemshop.pixAsPending.value"
      :saving-pix-mode="nuvemshop.savingPixMode.value"
      :downloading-template="nuvemshop.downloadingTemplate.value"
      :copied-key="nuvemshop.copiedKey.value"
      @toggle-pix-mode="nuvemshop.togglePixAsPending"
      @download-template="nuvemshop.downloadGtmTemplate"
      @copy="nuvemshop.copyText"
      @retry="nuvemshop.fetchScript"
    />

    <ShopifyIntegrationModal
      v-model="shopify.showModal.value"
      v-model:step="shopify.step.value"
      v-model:account-id="shopify.localAccountId.value"
      v-model:selected-pixel-id="shopify.selectedPixelId.value"
      v-model:secret-input="shopify.secretInput.value"
      :is-global-tenant-mode="shopify.isGlobalTenantMode.value"
      :can-manage-pixels="shopify.canManagePixels.value"
      :account-options="shopify.accountOptions.value"
      :pixel-options="shopify.pixelOptions.value"
      :loading-pixels="shopify.loadingPixels.value"
      :script-data="shopify.scriptData.value"
      :loading-script="shopify.loadingScript.value"
      :script-error="shopify.scriptError.value"
      :pix-as-pending="shopify.pixAsPending.value"
      :saving-pix-mode="shopify.savingPixMode.value"
      :copied-key="shopify.copiedKey.value"
      :has-webhook-secret="shopify.hasWebhookSecret.value"
      :masked-secret="shopify.maskedSecret.value"
      :saving-secret="shopify.savingSecret.value"
      @toggle-pix-mode="shopify.togglePixAsPending"
      @save-secret="shopify.saveWebhookSecret"
      @copy="shopify.copyText"
      @retry="shopify.fetchScript"
    />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { CheckCircle2 } from 'lucide-vue-next'
import TrayIntegrationModal from '~/components/integrations/TrayIntegrationModal.vue'
import NuvemshopIntegrationModal from '~/components/integrations/NuvemshopIntegrationModal.vue'
import ShopifyIntegrationModal from '~/components/integrations/ShopifyIntegrationModal.vue'
import { useTrayIntegration } from '~/composables/useTrayIntegration'
import { useNuvemshopIntegration } from '~/composables/useNuvemshopIntegration'
import { useShopifyIntegration } from '~/composables/useShopifyIntegration'

definePageMeta({ layout: 'app', middleware: 'auth' })

const { formatTitle } = useBranding()
useHead({ title: computed(() => formatTitle('E-commerce')) })

const tray = useTrayIntegration()
const nuvemshop = useNuvemshopIntegration()
const shopify = useShopifyIntegration()
</script>

<style scoped>
.ecommerce-page { display: flex; flex-direction: column; gap: 1.5rem; }
.page-header { display: flex; justify-content: space-between; align-items: flex-end; gap: 1rem; flex-wrap: wrap; }
.header-copy { display: flex; flex-direction: column; gap: 0.25rem; }
.page-title { font-family: var(--font-heading); font-size: var(--fs-3xl); font-weight: var(--fw-bold); color: var(--text-strong); margin: 0; }
.page-subtitle { font-family: var(--font-sans); font-size: var(--fs-lg); color: var(--text-2); margin: 0; }
.platforms-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(280px, 320px)); gap: 1rem; }
.platform-card { background: var(--surface-2); border: 1px solid var(--border); border-radius: 14px; padding: 1.125rem; display: flex; flex-direction: column; justify-content: space-between; gap: 1rem; box-shadow: var(--shadow-card); transition: border-color 0.18s ease, transform 0.18s ease; cursor: pointer; }
.platform-card:hover { transform: translateY(-2px); border-color: var(--brand-border); }
.platform-header { display: flex; align-items: center; gap: 0.875rem; }
.platform-logo { flex-shrink: 0; width: 46px; height: 46px; border-radius: 11px; background: var(--surface-1); border: 1px solid var(--border); overflow: hidden; display: flex; align-items: center; justify-content: center; }
.platform-logo img { width: 100%; height: 100%; object-fit: cover; }
.platform-info { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 0.2rem; }
.platform-name { font-family: var(--font-heading); font-size: var(--fs-lg); font-weight: var(--fw-semibold); color: var(--text-strong); }
.platform-desc { font-family: var(--font-sans); font-size: var(--fs-base); color: var(--text-2); line-height: 1.4; margin: 0; }
.card-footer { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; padding-top: 0.75rem; border-top: 1px solid var(--border-soft); }
.meta-pill { font-family: var(--font-sans); font-size: var(--fs-xs); font-weight: var(--fw-medium); color: var(--text-3); background: var(--surface-soft); padding: 0.2rem 0.5rem; border-radius: 6px; }
</style>
