import { onBeforeUnmount, watch } from 'vue'

let activeModalLocks = 0
let previousBodyOverflow = ''
let previousBodyOverscroll = ''
let previousDocumentOverflow = ''
let previousDocumentOverscroll = ''

function preventBackgroundTouch(event: TouchEvent) {
  const target = event.target as Element | null
  const scrollable = target && typeof target.closest === 'function'
    ? target.closest<HTMLElement>('[data-modal-scrollable]')
    : null

  if (!scrollable) {
    event.preventDefault()
    return
  }

  const touchY = event.touches[0]?.clientY
  const previousY = lastTouchY
  lastTouchY = touchY
  if (touchY === undefined || previousY === undefined) return

  const deltaY = touchY - previousY
  const atTop = scrollable.scrollTop <= 0
  const atBottom = scrollable.scrollTop + scrollable.clientHeight >= scrollable.scrollHeight - 1
  if ((atTop && deltaY > 0) || (atBottom && deltaY < 0)) event.preventDefault()
}

let lastTouchY: number | undefined
function rememberTouchPosition(event: TouchEvent) {
  lastTouchY = event.touches[0]?.clientY
}

function acquireScrollLock() {
  if (typeof document === 'undefined') return
  activeModalLocks += 1
  if (activeModalLocks !== 1) return

  previousBodyOverflow = document.body.style.overflow
  previousBodyOverscroll = document.body.style.overscrollBehavior
  previousDocumentOverflow = document.documentElement.style.overflow
  previousDocumentOverscroll = document.documentElement.style.overscrollBehavior
  document.body.style.overflow = 'hidden'
  document.body.style.overscrollBehavior = 'none'
  document.documentElement.style.overflow = 'hidden'
  document.documentElement.style.overscrollBehavior = 'none'
  document.addEventListener('touchstart', rememberTouchPosition, { passive: true })
  document.addEventListener('touchmove', preventBackgroundTouch, { passive: false })
}

function releaseScrollLock() {
  if (typeof document === 'undefined' || activeModalLocks === 0) return
  activeModalLocks -= 1
  if (activeModalLocks !== 0) return

  document.body.style.overflow = previousBodyOverflow
  document.body.style.overscrollBehavior = previousBodyOverscroll
  document.documentElement.style.overflow = previousDocumentOverflow
  document.documentElement.style.overscrollBehavior = previousDocumentOverscroll
  document.removeEventListener('touchstart', rememberTouchPosition)
  document.removeEventListener('touchmove', preventBackgroundTouch)
  lastTouchY = undefined
}

/** Locks background scrolling while a modal is open, but keeps its marked content scrollable. */
export function useModalScrollLock(isOpen: () => boolean): void {
  let held = false
  const stop = watch(isOpen, (open) => {
    if (open && !held) {
      acquireScrollLock()
      held = true
    } else if (!open && held) {
      releaseScrollLock()
      held = false
    }
  }, { immediate: true })

  onBeforeUnmount(() => {
    stop()
    if (held) releaseScrollLock()
  })
}
