import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import BulkJsonImportDialog from './BulkJsonImportDialog.vue'

const props = {
  isOpen: true,
  titleId: 'bulk-title',
  title: 'Import bulk data',
  description: 'Review a JSON batch before saving.',
  versionLabel: 'Domus JSON · v1',
  closeLabel: 'Close',
  cancelLabel: 'Cancel',
  confirmLabel: 'Import 2 entries',
  confirmDisabled: false,
  validateLabel: 'Validate JSON',
  validateDisabled: false,
  hasErrors: true
}

describe('BulkJsonImportDialog.vue', () => {
  it('renders validation errors before the tools and keeps the footer outside the scroll area', () => {
    const wrapper = mount(BulkJsonImportDialog, {
      props,
      slots: {
        errors: '<strong>Invalid JSON</strong>',
        tools: '<div class="tools-slot">Choose file</div>',
        default: '<textarea aria-label="JSON"></textarea>'
      },
      global: { stubs: { teleport: true } }
    })
    const body = wrapper.get('[data-testid="bulk-json-import-body"]')
    const errors = wrapper.get('[data-testid="bulk-json-import-errors"]')
    const tools = wrapper.get('.tools-slot')
    expect(errors.element.closest('[data-modal-scrollable]')).toBe(body.element)
    expect(errors.element.compareDocumentPosition(tools.element) & 4).toBe(4)
    expect(wrapper.get('[data-testid="bulk-json-import-confirm"]').element.parentElement?.parentElement).not.toBe(body.element)
    wrapper.unmount()
  })

  it('emits close on Escape and exposes explicit validate and confirm actions', async () => {
    const wrapper = mount(BulkJsonImportDialog, {
      props,
      global: { stubs: { teleport: true } }
    })
    await wrapper.get('[data-testid="bulk-json-import-dialog"]').trigger('keydown', { key: 'Escape' })
    expect(wrapper.emitted('close')).toHaveLength(1)
    await wrapper.get('[data-testid="bulk-json-import-validate"]').trigger('click')
    await wrapper.get('[data-testid="bulk-json-import-confirm"]').trigger('click')
    expect(wrapper.emitted('validate')).toHaveLength(1)
    expect(wrapper.emitted('confirm')).toHaveLength(1)
    wrapper.unmount()
  })
})
