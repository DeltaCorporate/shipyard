'use client'

import { useCallback, useEffect, useRef, useState } from 'react'

const REFRESH_MS = 5000

// useLive loads data, then again every 5 seconds, or `every` milliseconds, while the tab is visible. `key` names what is
// loaded: when it changes, the answers of the previous one are ignored.
export function useLive<T>(key: string, load: () => Promise<T>, live = true, every = REFRESH_MS) {
  const [state, setState] = useState<{ key: string; data?: T; error?: Error }>({ key })
  const loader = useRef(load)
  const currentKey = useRef(key)
  const lastRequest = useRef(0)
  useEffect(() => {
    loader.current = load
    currentKey.current = key
  })

  const reload = useCallback(async () => {
    const request = ++lastRequest.current
    const isCurrent = () => currentKey.current === key && lastRequest.current === request
    try {
      const data = await loader.current()
      if (isCurrent()) setState({ key, data })
    } catch (error) {
      // Keep the last data on screen: the page says that it is no longer up to date
      if (isCurrent()) {
        setState((previous) => ({ key, data: previous.key === key ? previous.data : undefined, error: error as Error }))
      }
    }
  }, [key])

  useEffect(() => {
    reload()
  }, [reload])

  useEffect(() => {
    if (!live) return
    let waiting = false
    const timer = setInterval(async () => {
      if (document.hidden || waiting) return
      waiting = true
      await reload()
      waiting = false
    }, every)
    return () => clearInterval(timer)
  }, [live, reload, every])

  const current = state.key === key ? state : { key }
  return { data: current.data, error: current.error, reload }
}
