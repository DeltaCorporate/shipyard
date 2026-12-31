'use client'

import { useState } from 'react'
import { Upload } from 'lucide-react'
import { CopyCommand, PageHeader, Panel } from '@/components/common'
import { PaasGenerator } from '@/components/PaasGenerator'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { Textarea } from '@/components/ui/textarea'
import { download, exampleYaml } from '@/lib/paas'

export default function DeployPage() {
  const [yaml, setYaml] = useState('')
  const [open, setOpen] = useState(false)

  return (
    <>
      <PageHeader title="Prepare a deployment" detail="The dashboard writes the file, the CLI deploys it" />
      <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_20rem]">
        <Panel
          title="paas.yaml"
          action={
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" size="sm" asChild>
                <label className="cursor-pointer focus-within:ring-[3px] focus-within:ring-ring/40">
                  <Upload strokeWidth={1.5} />Open a file
                  <input
                    type="file"
                    accept=".yaml,.yml"
                    className="sr-only"
                    onChange={async (event) => {
                      const input = event.target
                      const file = input.files?.[0]
                      if (file) setYaml(await file.text())
                      input.value = ''
                    }}
                  />
                </label>
              </Button>
              <Button variant="outline" size="sm" onClick={() => setYaml(exampleYaml)}>Use the example</Button>
              <Dialog open={open} onOpenChange={setOpen}>
                <DialogTrigger asChild><Button variant="outline" size="sm">Fill in a form</Button></DialogTrigger>
                <DialogContent className="max-h-[90dvh] max-w-[calc(100%-2rem)] overflow-y-auto xl:max-w-6xl">
                  <DialogHeader>
                    <DialogTitle>paas.yaml generator</DialogTitle>
                    <DialogDescription>The result replaces the text on the page</DialogDescription>
                  </DialogHeader>
                  <PaasGenerator onUse={(text) => { setYaml(text); setOpen(false) }} />
                </DialogContent>
              </Dialog>
            </div>
          }
        >
          <Textarea
            aria-label="Content of paas.yaml"
            spellCheck={false}
            value={yaml}
            onChange={(event) => setYaml(event.target.value)}
            placeholder={exampleYaml}
            className="min-h-[34rem] rounded-none border-x-0 bg-muted px-5 py-4 font-mono text-xs leading-5"
          />
          <div className="flex flex-wrap gap-2 p-5">
            <Button disabled={!yaml.trim()} onClick={() => download(yaml)}>Download paas.yaml</Button>
            <Button variant="ghost" disabled={!yaml} onClick={() => setYaml('')}>Clear</Button>
          </div>
        </Panel>

        <Panel title="From file to server">
          <ol className="space-y-5 px-5 pb-5 text-sm">
            {[
              ['Write the file', 'Open yours, start from the example or fill in the form'],
              ['Put it in your project', 'Download it as paas.yaml in the folder of the application'],
              ['Deploy from that folder', <CopyCommand key="command" command="shipyard deploy" />],
              ['Watch it start', 'The application appears on the overview'],
            ].map(([title, detail], i) => (
              <li key={i} className="flex gap-3">
                <span className="ribs flex h-5 w-8 shrink-0 items-center justify-center rounded-[3px] bg-primary text-xs text-white tabular-nums">{i + 1}</span>
                <div className="min-w-0"><p className="font-medium">{title}</p><div className="mt-1 text-muted-foreground">{detail}</div></div>
              </li>
            ))}
          </ol>
        </Panel>
      </div>
    </>
  )
}
