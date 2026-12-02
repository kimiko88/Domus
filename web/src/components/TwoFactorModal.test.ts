import { afterEach, describe, it, expect, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import encodeQR from 'qr'
import TwoFactorModal from './TwoFactorModal.vue'
import { apiClient } from '@/api/client'

afterEach(() => {
  vi.restoreAllMocks()
})

describe('TwoFactorModal.vue', () => {
  it('generates a real QR data URL locally from the otpauth URI', () => {
    const qrUrl = 'otpauth://totp/Domus:admin?secret=JBSWY3DPEHPK3PXP&issuer=Domus&algorithm=SHA1&digits=6&period=30'
    const wrapper = mount(TwoFactorModal, {
      props: {
        secret: 'JBSWY3DPEHPK3PXP',
        qrUrl,
      },
    })

    const qrImage = wrapper.find('img.qr-code-image')
    expect(qrImage.exists()).toBe(true)
    expect(qrImage.attributes('src')).toBe(encodeQR(qrUrl, 'data-url', {
      ecc: 'high',
      border: 4,
      scale: 6,
    }))
    expect(qrImage.attributes('src')).toMatch(/^data:image\/gif;base64,/)
    expect(wrapper.text()).toContain('JBSWY3DPEHPK3PXP')
    expect(wrapper.find('input#totp-code').exists()).toBe(true)
  })

  it('falls back to the manual secret when the QR URI is missing or invalid', () => {
    const wrapper = mount(TwoFactorModal, {
      props: {
        secret: 'JBSWY3DPEHPK3PXP',
        qrUrl: 'https://example.invalid/should-not-be-requested',
      },
    })

    expect(wrapper.find('img.qr-code-image').exists()).toBe(false)
    expect(wrapper.find('.qr-error').exists()).toBe(true)
    expect(wrapper.text()).toContain('JBSWY3DPEHPK3PXP')
  })

  it('submits the backend passcode field and transitions to backup-code success', async () => {
    const postSpy = vi.spyOn(apiClient, 'post').mockResolvedValue({
      status: 'success',
      message: 'Autenticazione a due fattori attivata con successo',
    } as any)

    const wrapper = mount(TwoFactorModal, {
      props: {
        secret: 'JBSWY3DPEHPK3PXP',
        initialBackupCodes: ['1234-5678', '8765-4321'],
      },
    })

    const input = wrapper.find('input#totp-code')
    await input.setValue('123456')
    await wrapper.find('form.verify-form').trigger('submit')

    await wrapper.vm.$nextTick()
    await wrapper.vm.$nextTick()

    expect(postSpy).toHaveBeenCalledWith('/api/v1/auth/2fa/verify-and-enable', {
      passcode: '123456',
    })
    expect(wrapper.text()).toContain('2FA attivata con successo!')
    expect(wrapper.text()).toContain('1234-5678')
    expect(wrapper.text()).toContain('8765-4321')
    expect(wrapper.emitted('enabled')).toBeTruthy()
  })
})
