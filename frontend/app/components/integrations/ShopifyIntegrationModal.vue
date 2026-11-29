<template>
  <BaseModal
    :model-value="modelValue"
    title="Integração Shopify"
    description="Configure em 2 passos: Custom Pixel nos Eventos do cliente e Webhook nativo para Pix e Boleto."
    size="xl"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="shopify-modal-stack">
      <div class="wizard-stepper">
        <button
          type="button"
          class="wizard-step-btn"
          :class="{ active: step === 1, done: step > 1 }"
          @click="emit('update:step', 1)"
        >
          <span class="step-dot">1</span>
          <span class="step-label">Eventos do cliente (Custom Pixel)</span>
        </button>
        <div class="step-divider" />
        <button
          type="button"
          class="wizard-step-btn"
          :class="{ active: step === 2 }"
          :disabled="!selectedPixelId || !scriptData"
          @click="emit('update:step', 2)"
        >
          <span class="step-dot">2</span>
          <span class="step-label">Webhook nativo (Pix e Boleto)</span>
        </button>
      </div>

      <div class="selectors-row">
        <div v-if="isGlobalTenantMode && accountOptions.length" class="selector-field">
          <span class="field-label">Empresa</span>
          <BaseDropdown
            :model-value="accountId"
            :options="accountOptions"
            placeholder="Selecione a empresa"
            @update:model-value="emit('update:accountId', String($event ?? ''))"
          />
        </div>

        <div class="selector-field">
          <span class="field-label">Pixel de destino</span>
          <div v-if="loadingPixels" class="state-hint">Carregando pixels...</div>
          <BaseDropdown
            v-else-if="pixelOptions.length"
            :model-value="selectedPixelId"
            :options="pixelOptions"
            placeholder="Selecione um pixel..."
            @update:model-value="emit('update:selectedPixelId', String($event ?? ''))"
          />
          <div v-else class="empty-inline">
            <span>Nenhum pixel ativo nesta empresa.</span>
            <BaseButton size="sm" variant="ghost" @click="goToPixels">Criar pixel</BaseButton>
          </div>
        </div>
      </div>

      <template v-if="selectedPixelId">
        <div v-if="loadingScript" class="loading-box">
          <div class="spinner" />
          <span>Gerando configuração da Shopify...</span>
        </div>

        <div v-else-if="scriptError" class="error-box">
          <span>{{ scriptError }}</span>
          <BaseButton size="sm" variant="ghost" @click="emit('retry')">Tentar novamente</BaseButton>
        </div>

        <template v-else-if="scriptData">
          <template v-if="step === 1">
            <div class="pix-strip">
              <BaseCheckbox
                :model-value="pixAsPending"
                :disabled="savingPixMode || loadingScript"
                label="Enviar Pix e Boleto gerados como pendentes (AddPaymentInfo)"
                hint="Aguarda o webhook orders/paid (ou aprovação manual em Confirmação de Vendas) antes de enviar Purchase."
                @update:model-value="emit('togglePixMode', Boolean($event))"
              />
              <BaseButton size="sm" variant="ghost" @click="goToSalesConfirmation">
                <template #iconLeft><ExternalLink :size="13" /></template>
                Confirmação de Vendas
              </BaseButton>
            </div>

            <div class="step-section">
              <span class="section-label">Passo 1 · Custom Pixel (Vitrine e Checkout)</span>
              <p class="section-desc">
                Na Shopify, acesse <strong>Configurações → Eventos do cliente → Adicionar pixel personalizado</strong>, cole o código abaixo, clique em <strong>Salvar</strong> e depois em <strong>Conectar</strong>. Não é necessário usar GTM.
              </p>
              <div class="code-box">
                <div class="code-toolbar">
                  <span class="code-title">Código JavaScript (Eventos do cliente)</span>
                  <BaseButton size="sm" variant="ghost" @click="emit('copy', scriptData.custom_pixel_code, 'pixel')">
                    <template #iconLeft>
                      <Check v-if="copiedKey === 'pixel'" :size="13" />
                      <Copy v-else :size="13" />
                    </template>
                    {{ copiedKey === 'pixel' ? 'Copiado' : 'Copiar' }}
                  </BaseButton>
                </div>
                <pre class="code-pre code-pre-tall"><code>{{ scriptData.custom_pixel_code }}</code></pre>
              </div>
            </div>
          </template>

          <ShopifyWebhookStep
            v-else
            :webhook-url="scriptData.webhook_url"
            :copied-key="copiedKey"
            :has-webhook-secret="hasWebhookSecret"
            :masked-secret="maskedSecret"
            :secret-input="secretInput"
            :saving-secret="savingSecret"
            :can-manage-pixels="canManagePixels"
            @update:secret-input="emit('update:secretInput', $event)"
            @copy="(text, key) => emit('copy', text, key)"
            @save-secret="emit('saveSecret')"
          />
        </template>
      </template>
    </div>

    <template #footer>
      <div class="wizard-footer">
        <BaseButton v-if="step === 2" variant="outline" @click="emit('update:step', 1)">
          <template #iconLeft><ArrowLeft :size="14" /></template>
          Voltar
        </BaseButton>
        <BaseButton v-else variant="ghost" @click="emit('update:modelValue', false)">
          Fechar
        </BaseButton>

        <BaseButton
          v-if="step === 1"
          variant="primary"
          :disabled="!selectedPixelId || !scriptData"
          @click="emit('update:step', 2)"
        >
          Próximo: Configurar Webhook
          <template #iconRight><ArrowRight :size="14" /></template>
        </BaseButton>
        <BaseButton v-else variant="primary" @click="emit('update:modelValue', false)">
          Concluir
        </BaseButton>
      </div>
    </template>
  </BaseModal>
</template>

<script setup lang="ts">
import { ArrowLeft, ArrowRight, Check, Copy, ExternalLink } from 'lucide-vue-next'
import ShopifyWebhookStep from '~/components/integrations/ShopifyWebhookStep.vue'
import type { ShopifyScriptResponse } from '~/composables/useShopifyIntegration'

interface OptionItem { value: string; label: string }

interface Props {
  modelValue: boolean
  step: 1 | 2
  isGlobalTenantMode: boolean
  canManagePixels: boolean
  accountId: string
  accountOptions: OptionItem[]
  pixelOptions: OptionItem[]
  selectedPixelId: string
  loadingPixels: boolean
  scriptData: ShopifyScriptResponse | null
  loadingScript: boolean
  scriptError: string
  pixAsPending: boolean
  savingPixMode: boolean
  copiedKey: string
  hasWebhookSecret: boolean
  maskedSecret: string
  secretInput: string
  savingSecret: boolean
}

defineProps<Props>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  'update:step': [value: 1 | 2]
  'update:accountId': [value: string]
  'update:selectedPixelId': [value: string]
  'update:secretInput': [value: string]
  togglePixMode: [value: boolean]
  saveSecret: []
  copy: [text: string, key: string]
  retry: []
}>()

const goToPixels = () => { emit('update:modelValue', false); navigateTo('/integracoes/pixels') }
const goToSalesConfirmation = () => { emit('update:modelValue', false); navigateTo('/integracoes/ecommerce/confirmacao-vendas') }
</script>

<style scoped>
.shopify-modal-stack { display: flex; flex-direction: column; gap: 1rem; }
.wizard-stepper { display: flex; align-items: center; gap: 0.75rem; padding: 0.625rem 0.875rem; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 10px; }
.wizard-step-btn { display: inline-flex; align-items: center; gap: 0.5rem; background: transparent; border: 0; padding: 0.2rem 0.35rem; cursor: pointer; color: var(--text-3); font-family: var(--font-sans); font-size: var(--fs-base); font-weight: var(--fw-medium); }
.wizard-step-btn:disabled { opacity: 0.5; cursor: not-allowed; }
.wizard-step-btn.active { color: var(--text-strong); font-weight: var(--fw-semibold); }
.wizard-step-btn.done { color: var(--brand); }
.step-dot { width: 1.5rem; height: 1.5rem; border-radius: 9999px; display: inline-flex; align-items: center; justify-content: center; font-size: var(--fs-xs); font-weight: var(--fw-bold); background: var(--surface-2); border: 1px solid var(--border); color: var(--text-2); }
.wizard-step-btn.active .step-dot { background: var(--brand); border-color: var(--brand); color: var(--brand-text); }
.wizard-step-btn.done .step-dot { background: var(--brand-soft); border-color: var(--brand-border); color: var(--brand); }
.step-divider { flex: 1; height: 1px; background: var(--border); }
.selectors-row { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 0.75rem; }
.selector-field { display: flex; flex-direction: column; gap: 0.35rem; }
.field-label, .section-label { font-family: var(--font-sans); font-size: var(--fs-xs); font-weight: var(--fw-semibold); text-transform: uppercase; letter-spacing: 0.05em; color: var(--text-3); }
.state-hint { font-size: var(--fs-base); color: var(--text-3); padding: 0.5rem 0; }
.empty-inline { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; padding: 0.5rem 0.75rem; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 8px; font-size: var(--fs-base); color: var(--text-2); }
.pix-strip { display: flex; align-items: center; justify-content: space-between; gap: 1rem; flex-wrap: wrap; padding: 0.875rem; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 10px; }
.section-desc { font-family: var(--font-sans); font-size: var(--fs-base); color: var(--text-2); line-height: 1.45; margin: 0; }
.step-section { display: flex; flex-direction: column; gap: 0.45rem; }
.code-box { background: var(--surface-deep); border: 1px solid var(--border); border-radius: 10px; overflow: hidden; }
.code-toolbar { display: flex; align-items: center; justify-content: space-between; padding: 0.45rem 0.75rem; background: var(--surface-soft-2); border-bottom: 1px solid var(--border-soft); }
.code-title { font-family: var(--font-sans); font-size: var(--fs-sm); font-weight: var(--fw-medium); color: var(--text-2); }
.code-pre { margin: 0; padding: 0.75rem; font-family: var(--font-mono); font-size: var(--fs-sm); color: var(--text-1); line-height: 1.5; overflow-x: auto; }
.code-pre-tall { max-height: 220px; }
.loading-box, .error-box { display: flex; align-items: center; justify-content: center; gap: 0.75rem; padding: 1.5rem; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 10px; font-size: var(--fs-base); color: var(--text-2); }
.error-box { justify-content: space-between; border-color: var(--danger); color: var(--danger); }
.spinner { width: 1.15rem; height: 1.15rem; border: 2px solid var(--border); border-top-color: var(--brand); border-radius: 50%; animation: spin 0.8s linear infinite; }
.wizard-footer { width: 100%; display: flex; align-items: center; justify-content: space-between; gap: 0.75rem; }
@keyframes spin { to { transform: rotate(360deg); } }
</style>
