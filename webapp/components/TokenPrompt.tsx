'use client'

import { useEffect, useState, type FormEvent } from 'react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { saveToken, UNAUTHORIZED_EVENT } from '@/lib/api'

// Asks for the API token when the API refuses a request without a valid one.
export function TokenPrompt() {
  const [open, setOpen] = useState(false)
  const [token, setToken] = useState('')
  const [dismissed, setDismissed] = useState(false)

  useEffect(() => {
    const ask = () => setOpen(true)
    window.addEventListener(UNAUTHORIZED_EVENT, ask)
    return () => window.removeEventListener(UNAUTHORIZED_EVENT, ask)
  }, [])

  const submit = (event: FormEvent) => {
    event.preventDefault()
    saveToken(token.trim())
    window.location.reload()
  }

  return (
    <Dialog open={open && !dismissed} onOpenChange={(next) => setDismissed(!next)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>API token required</DialogTitle>
          <DialogDescription>
            Enter the SHIPYARD_API_TOKEN of the Shipyard API. This browser tab keeps it until you close it.
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="api-token">Token</Label>
            <Input
              id="api-token"
              type="password"
              autoComplete="off"
              value={token}
              onChange={(event) => setToken(event.target.value)}
              pattern="\s*[!-~]+\s*"
              title="Letters, digits and simple symbols, without spaces"
              required
            />
          </div>
          <Button type="submit">Connect</Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}
