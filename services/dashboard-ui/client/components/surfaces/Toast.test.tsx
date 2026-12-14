import { afterEach, expect, test } from 'bun:test'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { useEffect } from 'react'
import { useToast } from '@/hooks/use-toast'
import { ToastProvider } from '@/providers/toast-provider'
import { Toast } from './Toast'

afterEach(cleanup)

const wait = (ms: number) =>
  act(() => new Promise((resolve) => setTimeout(resolve, ms)))

const AddToast = () => {
  const { addToast } = useToast()
  useEffect(() => {
    addToast(<Toast heading="Saved" timeout={1000} />)
  }, [])
  return null
}

test('hovering pauses a toast and leaving resumes with the time it had left', async () => {
  render(
    <ToastProvider>
      <AddToast />
    </ToastProvider>
  )
  const portal = document.getElementById('toast-portal')!

  await wait(100)
  fireEvent.mouseEnter(portal)
  await wait(1200)
  expect(screen.queryByText('Saved')).toBeTruthy()

  fireEvent.mouseLeave(portal)
  await wait(500)
  expect(screen.queryByText('Saved')).toBeTruthy()

  await wait(700)
  expect(screen.queryByText('Saved')).toBeNull()
})
