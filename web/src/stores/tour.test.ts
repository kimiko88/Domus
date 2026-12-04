import { describe, it, expect, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useTourStore, STORAGE_TOUR_COMPLETED, TOUR_STEP_COUNT } from './tour'

describe('useTourStore', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
  })

  it('initializes with default values', () => {
    const store = useTourStore()
    expect(store.isOpen).toBe(false)
    expect(store.currentStep).toBe(0)
    expect(store.totalSteps).toBe(TOUR_STEP_COUNT)
    expect(store.isCompleted).toBe(false)
  })

  it('starts the tour from step 0', () => {
    const store = useTourStore()
    store.currentStep = 4
    store.startTour()
    expect(store.isOpen).toBe(true)
    expect(store.currentStep).toBe(0)
  })

  it('steps forward and backward through tour', () => {
    const store = useTourStore()
    store.startTour()
    expect(store.currentStep).toBe(0)

    store.nextStep()
    expect(store.currentStep).toBe(1)

    store.prevStep()
    expect(store.currentStep).toBe(0)

    // Cannot step below 0
    store.prevStep()
    expect(store.currentStep).toBe(0)
  })

  it('completes the tour only after advancing beyond the actual last step', () => {
    const store = useTourStore()
    store.startTour()

    const lastStepIndex = store.totalSteps - 1
    store.goToStep(lastStepIndex - 1)
    expect(store.currentStep).toBe(lastStepIndex - 1)

    // Moving from the penultimate step to the last step must keep the tour open.
    store.nextStep()
    expect(store.currentStep).toBe(lastStepIndex)
    expect(store.isOpen).toBe(true)
    expect(store.isCompleted).toBe(false)
    expect(localStorage.getItem(STORAGE_TOUR_COMPLETED)).toBeNull()

    // Completion happens only when advancing from the actual last step.
    store.nextStep()
    expect(store.isOpen).toBe(false)
    expect(store.isCompleted).toBe(true)
    expect(localStorage.getItem(STORAGE_TOUR_COMPLETED)).toBe('true')
  })

  it('dismisses the tour for section navigation without marking it complete', () => {
    const store = useTourStore()
    store.startTour()
    store.goToStep(3)
    store.dismissTour()
    expect(store.isOpen).toBe(false)
    expect(store.currentStep).toBe(3)
    expect(store.isCompleted).toBe(false)
    expect(localStorage.getItem(STORAGE_TOUR_COMPLETED)).toBeNull()
  })

  it('skips tour and persists completion flag', () => {
    const store = useTourStore()
    store.startTour()
    store.skipTour()
    expect(store.isOpen).toBe(false)
    expect(store.isCompleted).toBe(true)
    expect(localStorage.getItem(STORAGE_TOUR_COMPLETED)).toBe('true')
  })

  it('resets tour and clears completion flag', () => {
    localStorage.setItem(STORAGE_TOUR_COMPLETED, 'true')
    const store = useTourStore()
    expect(store.isCompleted).toBe(true)

    store.resetTour()
    expect(store.isOpen).toBe(true)
    expect(store.currentStep).toBe(0)
    expect(store.isCompleted).toBe(false)
    expect(localStorage.getItem(STORAGE_TOUR_COMPLETED)).toBeNull()
  })

  it('auto-starts tour if not previously completed', () => {
    const store = useTourStore()
    store.checkAutoStart()
    expect(store.isOpen).toBe(true)
  })

  it('does not auto-start if already completed in localStorage', () => {
    localStorage.setItem(STORAGE_TOUR_COMPLETED, 'true')
    const store = useTourStore()
    store.checkAutoStart()
    expect(store.isOpen).toBe(false)
  })
})
