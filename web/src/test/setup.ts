import '@testing-library/jest-dom'
import { afterEach, vi } from 'vitest'
import { cleanup } from '@testing-library/react'

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

// jsdom lacks matchMedia / ResizeObserver used by some UI libs (ReactFlow).
if (!window.matchMedia) {
  window.matchMedia = () =>
    ({ matches: false, addListener: () => {}, removeListener: () => {} }) as any
}
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
;(globalThis as any).ResizeObserver = (globalThis as any).ResizeObserver || ResizeObserverStub
