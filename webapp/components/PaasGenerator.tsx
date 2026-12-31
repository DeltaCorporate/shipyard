'use client'

import { useId, useState } from 'react'
import { Plus, Upload, X } from 'lucide-react'
import { CopyCommand, Panel } from '@/components/common'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { cleanDomain, download, formErrors, initialForm, isHostname, isVariableName, mergeEnv, parseEnvFile, toYaml, type PaasForm } from '@/lib/paas'

const registries = [
  ['', 'Docker Hub, or a full address'],
  ['ghcr.io/', 'GitHub'],
  ['registry.gitlab.com/', 'GitLab'],
  ['gcr.io/', 'Google'],
] as const

function Field({ label, hint, error, ...input }: { label: string; hint?: string; error?: string } & React.ComponentProps<'input'>) {
  const id = useId()
  return (
    <div className="space-y-2">
      <Label htmlFor={id}>{label}</Label>
      <Input id={id} aria-invalid={!!error} aria-describedby={error || hint ? `${id}-note` : undefined} className={error && 'border-negative'} {...input} />
      {(error || hint) && <p id={`${id}-note`} className={`text-xs ${error ? 'text-negative-ink' : 'text-muted-foreground'}`}>{error || hint}</p>}
    </div>
  )
}

function Toggle({ label, detail, checked, onChange }: { label: string; detail: string; checked: boolean; onChange: (checked: boolean) => void }) {
  return (
    <label className="flex cursor-pointer items-start gap-3 text-sm">
      <input type="checkbox" checked={checked} onChange={(event) => onChange(event.target.checked)} className="mt-0.5 size-4 accent-primary" />
      <span><span className="font-medium">{label}</span><span className="mt-0.5 block text-muted-foreground">{detail}</span></span>
    </label>
  )
}

export function PaasGenerator({ onUse }: { onUse?: (yaml: string) => void }) {
  const [form, setForm] = useState<PaasForm>(initialForm)
  const [copied, setCopied] = useState(false)
  const set = (changes: Partial<PaasForm>) => setForm((previous) => ({ ...previous, ...changes }))
  const errors = formErrors(form)
  const invalid = Object.keys(errors).length > 0
  const yaml = toYaml(form)
  const field = (key: 'name' | 'image' | 'port' | 'namespace' | 'externalPort' | 'cpu' | 'memory' | 'min' | 'max' | 'targetCpu' | 'liveness' | 'readiness') => ({
    value: form[key],
    error: errors[key],
    onChange: (event: React.ChangeEvent<HTMLInputElement>) => set({ [key]: event.target.value }),
  })
  const registry = [...registries].reverse().find(([prefix]) => form.image.startsWith(prefix))![0]

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(yaml)
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    } catch {
      // Browsers refuse the clipboard over plain HTTP: the text can still be selected
    }
  }

  return (
    <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,28rem)]">
      <div className="min-w-0 space-y-6">
        <Panel title="Application">
          <div className="grid gap-5 px-5 pb-5 sm:grid-cols-2">
            <Field label="Name" {...field('name')} />
            <Field label="Namespace" placeholder={form.name} hint="Optional, the name by default" {...field('namespace')} />
            <div className="space-y-2">
              <Label htmlFor="registry">Registry</Label>
              <Select
                value={registry || 'none'}
                onValueChange={(value) => set({ image: (value === 'none' ? '' : value) + form.image.slice(registry.length) })}
              >
                <SelectTrigger id="registry"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {registries.map(([prefix, label]) => <SelectItem key={label} value={prefix || 'none'}>{label}</SelectItem>)}
                </SelectContent>
              </Select>
            </div>
            <Field label="Image" {...field('image')} />
            <Field label="Port" inputMode="numeric" hint="The one your image listens on" {...field('port')} />
          </div>
        </Panel>

        <Panel title="Access">
          <div className="space-y-5 px-5 pb-5">
            <div className="space-y-2">
              <p className="text-sm font-medium">Domains</p>
              {form.domains.map((domain, i) => {
                const change = (value: string) => set({ domains: form.domains.map((old, j) => (j === i ? value : old)) })
                return (
                  <div key={i} className="flex gap-2">
                    <Input aria-label={`Domain ${i + 1}`} aria-invalid={!!domain && !isHostname(domain)} aria-describedby={errors.domains && 'domains-note'} className={domain && !isHostname(domain) ? 'border-negative' : undefined} placeholder="my-app.example.com" value={domain} onChange={(event) => change(event.target.value.trim())} onBlur={() => change(cleanDomain(domain))} />
                    <Button variant="ghost" size="icon" aria-label={`Remove domain ${i + 1}`} onClick={() => set({ domains: form.domains.filter((_, j) => j !== i) })}><X strokeWidth={1.5} /></Button>
                  </div>
                )
              })}
              {errors.domains && <p id="domains-note" className="text-xs text-negative-ink">{errors.domains}</p>}
              <Button variant="outline" size="sm" onClick={() => set({ domains: [...form.domains, ''] })}><Plus strokeWidth={1.5} />Add a domain</Button>
            </div>
            <Toggle label="Open a port on the server" detail="Reach the application without a domain, by the address of the server (NodePort)" checked={form.nodePort} onChange={(nodePort) => set({ nodePort })} />
            {form.nodePort && <div className="sm:w-1/2"><Field label="Server port" inputMode="numeric" {...field('externalPort')} /></div>}
          </div>
        </Panel>

        <Panel title="Resources and scaling">
          <div className="grid gap-5 px-5 pb-5 sm:grid-cols-2">
            <Field label="CPU per pod" hint="1000m is one core" {...field('cpu')} />
            <Field label="Memory per pod" hint="For example 256Mi or 1Gi" {...field('memory')} />
          </div>
          <div className="grid gap-5 px-5 pb-5 sm:grid-cols-3">
            <Field label="Minimum pods" inputMode="numeric" {...field('min')} />
            <Field label="Maximum pods" inputMode="numeric" {...field('max')} />
            <Field label="Target CPU, %" inputMode="numeric" {...field('targetCpu')} />
          </div>
        </Panel>

        <Panel title="Environment variables">
          <div className="space-y-2 px-5 pb-5">
            {form.env.map((variable, i) => {
              const change = (changes: Partial<typeof variable>) => set({ env: form.env.map((old, j) => (j === i ? { ...old, ...changes } : old)) })
              return (
                <div key={i} className="flex gap-2">
                  <Input aria-label={`Name of variable ${i + 1}`} placeholder="NAME" value={variable.key} onChange={(event) => change({ key: event.target.value.trim() })} aria-invalid={!!variable.key && !isVariableName(variable.key)} aria-describedby={errors.env && 'env-note'} className={`font-mono ${variable.key && !isVariableName(variable.key) ? 'border-negative' : ''}`} />
                  {variable.value.includes('\n')
                    ? <Textarea aria-label={`Value of variable ${i + 1}`} value={variable.value} onChange={(event) => change({ value: event.target.value })} className="font-mono" />
                    : <Input aria-label={`Value of variable ${i + 1}`} placeholder="value" value={variable.value} onChange={(event) => change({ value: event.target.value })} className="font-mono" />}
                  <Button variant="ghost" size="icon" aria-label={`Remove variable ${i + 1}`} onClick={() => set({ env: form.env.filter((_, j) => j !== i) })}><X strokeWidth={1.5} /></Button>
                </div>
              )
            })}
            {errors.env && <p id="env-note" className="text-xs text-negative-ink">{errors.env}</p>}
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" size="sm" onClick={() => set({ env: [...form.env, { key: '', value: '' }] })}><Plus strokeWidth={1.5} />Add a variable</Button>
              <Button variant="outline" size="sm" asChild>
                <label className="cursor-pointer focus-within:ring-[3px] focus-within:ring-ring/40">
                  <Upload strokeWidth={1.5} />Import a .env file
                  <input
                    type="file"
                    className="sr-only"
                    onChange={async (event) => {
                      const input = event.target
                      const file = input.files?.[0]
                      if (!file) return
                      const added = parseEnvFile(await file.text())
                      setForm((previous) => ({ ...previous, env: mergeEnv(previous.env, added) }))
                      input.value = ''
                    }}
                  />
                </label>
              </Button>
            </div>
            <p className="pt-1 text-xs text-muted-foreground">Put passwords under <code className="font-mono">secrets:</code> in the file instead: Shipyard sends them to the cluster and does not keep them</p>
          </div>
        </Panel>

        <Panel title="Health and delivery">
          <div className="space-y-5 px-5 pb-5">
            <Toggle label="Health checks" detail="Kubernetes calls these pages and restarts a pod that stops answering" checked={form.health} onChange={(health) => set({ health })} />
            {form.health && (
              <div className="grid gap-5 sm:grid-cols-2">
                <Field label="Liveness path" {...field('liveness')} />
                <Field label="Readiness path" {...field('readiness')} />
              </div>
            )}
            <Toggle label="Images come from a CI/CD pipeline" detail="Later deployments keep the image that your pipeline set with kubectl set image" checked={form.cicd} onChange={(cicd) => set({ cicd })} />
          </div>
        </Panel>
      </div>

      <Panel title="paas.yaml" className="xl:sticky xl:top-8">
        <pre className="max-h-[32rem] overflow-auto border-y bg-muted px-5 py-4 font-mono text-xs leading-5">{yaml}</pre>
        <div className="space-y-4 p-5">
          {invalid && <p role="status" className="text-sm text-negative-ink">Correct the marked fields first</p>}
          <div className="flex flex-wrap gap-2">
            {onUse
              ? <Button disabled={invalid} onClick={() => onUse(yaml)}>Use this file</Button>
              : <Button disabled={invalid} onClick={() => download(yaml)}>Download</Button>}
            <Button variant="outline" disabled={invalid} onClick={copy}>{copied ? 'Copied' : 'Copy'}</Button>
          </div>
          {!onUse && <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">Then, in its folder<CopyCommand command="shipyard deploy" /></div>}
        </div>
      </Panel>
    </div>
  )
}
