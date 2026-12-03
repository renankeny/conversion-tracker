<template>
  <BaseModal
    :model-value="modelValue"
    :title="modalTitle"
    size="sm"
    @update:model-value="$emit('update:modelValue', $event)"
  >
    <div class="pause-modal-body">
      <p class="pause-message">{{ modalMessage }}</p>

      <div v-if="currentlyEnabled" class="reason-field">
        <BaseInput
          v-model="reason"
          label="Motivo da pausa (opcional)"
          placeholder="Ex: Pendência financeira ou solicitação do cliente"
        />
        <span class="reason-hint">Se informado, este motivo será exibido na tela de acesso suspenso.</span>
      </div>
    </div>

    <template #footer>
      <BaseButton variant="ghost" @click="$emit('update:modelValue', false)">Cancelar</BaseButton>
      <BaseButton
        :variant="currentlyEnabled ? 'danger' : 'success'"
        :loading="loading"
        @click="onConfirm"
      >
        {{ confirmLabel }}
      </BaseButton>
    </template>
  </BaseModal>
</template>

<script setup lang="ts">
const props = withDefaults(defineProps<{
  modelValue: boolean
  targetType: 'account' | 'user'
  targetName: string
  currentlyEnabled: boolean
  loading?: boolean
}>(), {
  loading: false,
})

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  confirm: [reason: string]
}>()

const reason = ref('')

watch(
  () => props.modelValue,
  (open) => {
    if (open) reason.value = ''
  },
)

const modalTitle = computed(() => {
  const entity = props.targetType === 'account' ? 'empresa' : 'usuário'
  return props.currentlyEnabled ? `Pausar ${entity}?` : `Reativar ${entity}?`
})

const modalMessage = computed(() => {
  if (!props.currentlyEnabled) {
    if (props.targetType === 'account') {
      return `Ao reativar "${props.targetName}", o acesso ao painel, rastreamento, webhooks, WhatsApp e portal do cliente voltarão a funcionar imediatamente.`
    }
    return `Ao reativar "${props.targetName}", o usuário voltará a ter acesso imediato ao painel.`
  }
  if (props.targetType === 'account') {
    return `Ao pausar "${props.targetName}", tudo desta empresa será interrompido imediatamente: acesso dos usuários ao painel, scripts de rastreamento, eventos, webhooks, WhatsApp, links rastreáveis e portal do cliente.`
  }
  return `Ao pausar "${props.targetName}", o acesso do usuário ao painel será bloqueado imediatamente e ele verá a tela de usuário sem acesso.`
})

const confirmLabel = computed(() => {
  const entity = props.targetType === 'account' ? 'empresa' : 'usuário'
  return props.currentlyEnabled ? `Pausar ${entity}` : `Reativar ${entity}`
})

const onConfirm = () => {
  emit('confirm', reason.value.trim())
}
</script>

<style scoped>
.pause-modal-body { display: flex; flex-direction: column; gap: 1rem; }
.pause-message { font-size: var(--fs-md); color: var(--text-1); line-height: 1.55; margin: 0; }
.reason-field { display: flex; flex-direction: column; gap: 0.35rem; }
.reason-hint { font-size: var(--fs-xs); color: var(--text-3); }
</style>
