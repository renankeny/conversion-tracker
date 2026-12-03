import type { Account, CreateAccountInput, UpdateAccountInput } from '#shared/types'
import { errorMessage } from '~/utils/errorMessage'

export const useAccountsPage = () => {
  const accountsAPI = useAccounts()
  const { accounts, selectedAccountId, activeAccount, switchAccount } = useAccountNavigation()
  const toast = useToast()

  const loading = ref(false)
  const searchQuery = ref('')
  const statusFilter = ref<'all' | 'enabled' | 'disabled'>('all')
  const modalOpen = ref(false)
  const editingAccount = ref<Account | null>(null)
  const saving = ref(false)
  const deleteOpen = ref(false)
  const deletingAccount = ref<Account | null>(null)
  const deletingNow = ref(false)
  const pauseOpen = ref(false)
  const pausingAccount = ref<Account | null>(null)
  const pausingNow = ref(false)

  const statusFilterOptions = [
    { value: 'all', label: 'Todos os status' },
    { value: 'enabled', label: 'Apenas ativas' },
    { value: 'disabled', label: 'Apenas pausadas' },
  ]

  const activeAccountsCount = computed(() => accounts.value.filter((a) => a.enabled).length)
  const totalPixelsCount = computed(() => accounts.value.reduce((sum, a) => sum + (a.pixels_count ?? 0), 0))

  const filteredAccounts = computed(() => {
    const q = searchQuery.value.trim().toLowerCase()
    return accounts.value.filter((a) => {
      if (statusFilter.value === 'enabled' && !a.enabled) return false
      if (statusFilter.value === 'disabled' && a.enabled) return false
      if (!q) return true
      return (
        a.name.toLowerCase().includes(q) ||
        a.slug.toLowerCase().includes(q) ||
        String(a.id).includes(q.replace('#', ''))
      )
    })
  })

  const deleteConfirmMessage = computed(() => {
    const acc = deletingAccount.value
    if (!acc) return ''
    if ((acc.pixels_count ?? 0) > 0) {
      return `A empresa "${acc.name}" possui ${acc.pixels_count} pixel(s) vinculado(s). Ao removê-la, os pixels, eventos e leads desta empresa serão excluídos permanentemente.`
    }
    return `Tem certeza que deseja remover a empresa "${acc.name}"? Esta ação não pode ser desfeita.`
  })

  const fetchAccounts = async () => {
    loading.value = true
    try {
      await accountsAPI.list()
    } catch (error: unknown) {
      toast.error('Erro', errorMessage(error, 'Falha ao carregar empresas'))
    } finally {
      loading.value = false
    }
  }

  const openNewAccount = () => { editingAccount.value = null; modalOpen.value = true }
  const openEditAccount = (acc: Account) => { editingAccount.value = acc; modalOpen.value = true }
  const askToggleStatus = (acc: Account) => { pausingAccount.value = acc; pauseOpen.value = true }
  const askDeleteAccount = (acc: Account) => { deletingAccount.value = acc; deleteOpen.value = true }

  const onSelectInPanel = (acc: Account) => {
    toast.success('Empresa selecionada', `Alternando painel para "${acc.name}"...`)
    switchAccount(acc.id)
  }

  const onSaveAccount = async (payload: CreateAccountInput & UpdateAccountInput) => {
    if (!payload.name?.trim()) return toast.error('Erro', 'O nome da empresa é obrigatório')
    saving.value = true
    try {
      if (editingAccount.value) {
        const updated = await accountsAPI.update(editingAccount.value.id, payload)
        toast.success('Empresa atualizada', `"${updated.name}" foi salva com sucesso`)
        modalOpen.value = false
        editingAccount.value = null
        return
      }
      const created = await accountsAPI.create(payload)
      toast.success('Empresa cadastrada', `"${created.name}" já está disponível no painel`)
      modalOpen.value = false
    } catch (error: unknown) {
      toast.error('Erro ao salvar', errorMessage(error, 'Não foi possível salvar a empresa'))
    } finally {
      saving.value = false
    }
  }

  const onConfirmToggleStatus = async (reason: string) => {
    const target = pausingAccount.value
    if (!target) return
    pausingNow.value = true
    try {
      const updated = await accountsAPI.setStatus(target.id, !target.enabled, reason)
      const label = updated.enabled ? 'reativada' : 'pausada'
      toast.success(`Empresa ${label}`, `"${updated.name}" foi ${label} com sucesso`)
      pauseOpen.value = false
      pausingAccount.value = null
    } catch (error: unknown) {
      toast.error('Erro', errorMessage(error, 'Não foi possível alterar o status da empresa'))
    } finally {
      pausingNow.value = false
    }
  }

  const onConfirmDelete = async () => {
    if (!deletingAccount.value) return
    deletingNow.value = true
    try {
      const removedName = deletingAccount.value.name
      await accountsAPI.remove(deletingAccount.value.id)
      toast.success('Empresa removida', `"${removedName}" foi removida com sucesso`)
      deleteOpen.value = false
      deletingAccount.value = null
    } catch (error: unknown) {
      toast.error('Erro ao remover', errorMessage(error, 'Não foi possível remover a empresa'))
    } finally {
      deletingNow.value = false
    }
  }

  return {
    accounts, selectedAccountId, activeAccount, loading, searchQuery, statusFilter, statusFilterOptions,
    modalOpen, editingAccount, saving, deleteOpen, deletingAccount, deletingNow, pauseOpen, pausingAccount,
    pausingNow, activeAccountsCount, totalPixelsCount, filteredAccounts, deleteConfirmMessage,
    fetchAccounts, openNewAccount, openEditAccount, askToggleStatus, askDeleteAccount,
    onSelectInPanel, onSaveAccount, onConfirmToggleStatus, onConfirmDelete,
  }
}
