<template>
  <BaseModal
    :model-value="modelValue"
    title="Integração Tray"
    description="Instale via Google Tag Manager para rastrear vitrine e EasyCheckout automaticamente."
    size="xl"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="tray-modal-stack">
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
        <div class="gtm-web-notice">
          <AlertTriangle :size="16" class="notice-icon" />
          <p class="notice-text">
            <strong>Use um contêiner Web no Google Tag Manager.</strong>
            Crie ou selecione um contêiner do tipo <strong>Web</strong>. <strong>Não</strong> utilize contêiner <strong>Server (Servidor)</strong>.
          </p>
        </div>

        <div class="pix-strip">
          <BaseCheckbox
            :model-value="pixAsPending"
            :disabled="savingPixMode || loadingScript"
            label="Enviar Pix e Boleto gerados como pendentes (AddPaymentInfo)"
            hint="Evita falsas compras na Meta/Google/TikTok. Os pedidos aparecem em Confirmação de Vendas para aprovação manual."
            @update:model-value="emit('togglePixMode', Boolean($event))"
          />
          <BaseButton size="sm" variant="ghost" @click="goToSalesConfirmation">
            <template #iconLeft><ExternalLink :size="13" /></template>
            Confirmação de Vendas
          </BaseButton>
        </div>

        <div v-if="loadingScript" class="loading-box">
          <div class="spinner" />
          <span>Gerando scripts da Tray...</span>
        </div>

        <div v-else-if="scriptError" class="error-box">
          <span>{{ scriptError }}</span>
          <BaseButton size="sm" variant="ghost" @click="emit('retry')">Tentar novamente</BaseButton>
        </div>

        <template v-else-if="scriptData">
          <div class="quick-import-strip">
            <div class="quick-import-copy">
              <div class="quick-title-row">
                <span class="section-title">Instalação rápida no GTM</span>
                <BaseBadge variant="success">Recomendado</BaseBadge>
              </div>
              <p class="section-desc">
                Baixe o template e, no seu contêiner <strong>Web</strong> do GTM, acesse <strong>Administrador → Importar contêiner → Mesclar</strong>. Ele já configura a vitrine e o EasyCheckout.
              </p>
            </div>
            <BaseButton
              variant="primary"
              size="sm"
              :loading="downloadingTemplate"
              @click="emit('downloadTemplate')"
            >
              <template #iconLeft><Download :size="14" /></template>
              Baixar Template GTM (.json)
            </BaseButton>
          </div>

          <div class="step-section">
            <span class="section-label">Etapa 1 · Tag HTML (Vitrine / All Pages)</span>
            <p class="section-desc">
              No GTM, crie uma tag <strong>HTML Personalizado</strong>, cole o código abaixo e acione em <strong>All Pages</strong>.
            </p>
            <div class="code-box">
              <div class="code-toolbar">
                <span class="code-title">Tag HTML (Vitrine)</span>
                <BaseButton size="sm" variant="ghost" @click="emit('copy', scriptData.loader_snippet, 'loader')">
                  <template #iconLeft>
                    <Check v-if="copiedKey === 'loader'" :size="13" />
                    <Copy v-else :size="13" />
                  </template>
                  {{ copiedKey === 'loader' ? 'Copiado' : 'Copiar' }}
                </BaseButton>
              </div>
              <pre class="code-pre"><code>{{ scriptData.loader_snippet }}</code></pre>
            </div>
          </div>

          <div class="step-section">
            <span class="section-label">Etapa 2 · Variável JavaScript (EasyCheckout)</span>
            <p class="section-desc">
              Crie uma variável <strong>JavaScript Personalizado</strong> chamada <code>tray</code> com o código abaixo e vincule na sua tag do Google (<strong>Google Tag / GA4</strong>) adicionando o parâmetro <code>trk_tray_init</code> com valor <code>&#123;&#123;tray&#125;&#125;</code>.
            </p>
            <div class="code-box">
              <div class="code-toolbar">
                <span class="code-title">Variável JS Personalizada (Nome: tray)</span>
                <BaseButton size="sm" variant="ghost" @click="emit('copy', scriptData.gtm_script, 'gtm')">
                  <template #iconLeft>
                    <Check v-if="copiedKey === 'gtm'" :size="13" />
                    <Copy v-else :size="13" />
                  </template>
                  {{ copiedKey === 'gtm' ? 'Copiado' : 'Copiar' }}
                </BaseButton>
              </div>
              <pre class="code-pre code-pre-tall"><code>{{ scriptData.gtm_script }}</code></pre>
            </div>
          </div>
        </template>
      </template>
    </div>

    <template #footer>
      <BaseButton variant="ghost" @click="emit('update:modelValue', false)">Fechar</BaseButton>
    </template>
  </BaseModal>
</template>

<script setup lang="ts">
import { AlertTriangle, Check, Copy, Download, ExternalLink } from 'lucide-vue-next'
import type { TrayScriptResponse } from '~/composables/useTrayIntegration'

interface OptionItem {
  value: string
  label: string
}

interface Props {
  modelValue: boolean
  isGlobalTenantMode: boolean
  accountId: string
  accountOptions: OptionItem[]
  pixelOptions: OptionItem[]
  selectedPixelId: string
  loadingPixels: boolean
  scriptData: TrayScriptResponse | null
  loadingScript: boolean
  scriptError: string
  pixAsPending: boolean
  savingPixMode: boolean
  downloadingTemplate: boolean
  copiedKey: string
}

defineProps<Props>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  'update:accountId': [value: string]
  'update:selectedPixelId': [value: string]
  togglePixMode: [value: boolean]
  downloadTemplate: []
  copy: [text: string, key: string]
  retry: []
}>()

const goToPixels = () => {
  emit('update:modelValue', false)
  navigateTo('/integracoes/pixels')
}

const goToSalesConfirmation = () => {
  emit('update:modelValue', false)
  navigateTo('/integracoes/ecommerce/confirmacao-vendas')
}
</script>

<style scoped>
.tray-modal-stack { display: flex; flex-direction: column; gap: 1rem; }
.selectors-row { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 0.75rem; }
.selector-field { display: flex; flex-direction: column; gap: 0.35rem; }
.field-label, .section-label { font-family: var(--font-sans); font-size: var(--fs-xs); font-weight: var(--fw-semibold); text-transform: uppercase; letter-spacing: 0.05em; color: var(--text-3); }
.state-hint { font-size: var(--fs-base); color: var(--text-3); padding: 0.5rem 0; }
.empty-inline { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; padding: 0.5rem 0.75rem; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 8px; font-size: var(--fs-base); color: var(--text-2); }
.gtm-web-notice { display: flex; align-items: flex-start; gap: 0.625rem; padding: 0.75rem 0.875rem; background: var(--warning-soft); border: 1px solid var(--warning); border-radius: 10px; }
.notice-icon { color: var(--warning); flex-shrink: 0; margin-top: 0.1rem; }
.notice-text { font-family: var(--font-sans); font-size: var(--fs-base); color: var(--text-1); line-height: 1.45; margin: 0; }
.pix-strip, .quick-import-strip { display: flex; align-items: center; justify-content: space-between; gap: 1rem; flex-wrap: wrap; padding: 0.875rem; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 10px; }
.quick-import-strip { border-color: var(--brand-border); background: var(--brand-soft); }
.quick-import-copy { flex: 1; min-width: 220px; display: flex; flex-direction: column; gap: 0.25rem; }
.quick-title-row { display: flex; align-items: center; justify-content: flex-start; gap: 0.5rem; flex-wrap: wrap; }
.section-title { font-family: var(--font-heading); font-size: var(--fs-lg); font-weight: var(--fw-semibold); color: var(--text-strong); }
.section-desc { font-family: var(--font-sans); font-size: var(--fs-base); color: var(--text-2); line-height: 1.45; margin: 0; }
.section-desc code { font-family: var(--font-mono); font-size: var(--fs-sm); background: var(--surface-deep); color: var(--brand); padding: 0.1rem 0.35rem; border-radius: 4px; }
.step-section { display: flex; flex-direction: column; gap: 0.45rem; padding-top: 0.75rem; border-top: 1px solid var(--border-soft); }
.code-box { background: var(--surface-deep); border: 1px solid var(--border); border-radius: 10px; overflow: hidden; }
.code-toolbar { display: flex; align-items: center; justify-content: space-between; padding: 0.45rem 0.75rem; background: var(--surface-soft-2); border-bottom: 1px solid var(--border-soft); }
.code-title { font-family: var(--font-sans); font-size: var(--fs-sm); font-weight: var(--fw-medium); color: var(--text-2); }
.code-pre { margin: 0; padding: 0.75rem; font-family: var(--font-mono); font-size: var(--fs-sm); color: var(--text-1); line-height: 1.5; overflow-x: auto; max-height: 130px; }
.code-pre-tall { max-height: 170px; word-break: break-all; white-space: pre-wrap; }
.loading-box, .error-box { display: flex; align-items: center; justify-content: center; gap: 0.75rem; padding: 1.5rem; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 10px; font-size: var(--fs-base); color: var(--text-2); }
.error-box { justify-content: space-between; border-color: var(--danger); color: var(--danger); }
.spinner { width: 1.15rem; height: 1.15rem; border: 2px solid var(--border); border-top-color: var(--brand); border-radius: 50%; animation: spin 0.8s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
</style>
