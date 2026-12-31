'use client'

import { useState } from 'react'
import Link from 'next/link'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { YamlGenerator } from '@/components/YamlGenerator'
import { ArrowLeft, Download, FileText, Upload } from 'lucide-react'

export default function DeployPage() {
  const [yamlContent, setYamlContent] = useState('')
  const [fileName, setFileName] = useState('')

  const handleFileUpload = (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0]
    if (!file) return

    setFileName(file.name)
    const reader = new FileReader()
    reader.onload = (e) => {
      const content = e.target?.result as string
      setYamlContent(content)
    }
    reader.readAsText(file)
    event.target.value = ''
  }

  const handleDownload = () => {
    const url = URL.createObjectURL(new Blob([yamlContent], { type: 'application/yaml' }))
    const link = document.createElement('a')
    link.href = url
    link.download = 'paas.yaml'
    link.click()
    URL.revokeObjectURL(url)
  }

  return (
    <div className="min-h-screen bg-gradient-to-br from-slate-50 to-slate-100">
      {/* Header */}
      <header className="border-b bg-white/50 backdrop-blur-sm sticky top-0 z-10">
        <div className="container mx-auto px-6 py-4">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-4">
              <Button variant="ghost" asChild>
                <Link href="/">
                  <ArrowLeft className="w-4 h-4 mr-2" />
                  Back
                </Link>
              </Button>
              <div>
                <h1 className="text-2xl font-bold text-slate-900">Prepare a Deployment</h1>
                <p className="text-sm text-slate-600">Write your paas.yaml, then deploy it with the CLI</p>
              </div>
            </div>
            <Button variant="outline" asChild>
              <Link href="/apps">View Apps</Link>
            </Button>
          </div>
        </div>
      </header>

      {/* Main Content */}
      <main className="container mx-auto px-6 py-8 max-w-4xl">
        {/* Instructions */}
        <Card className="mb-8">
          <CardHeader>
            <CardTitle>How to Deploy</CardTitle>
            <CardDescription>Follow these steps to deploy your application</CardDescription>
          </CardHeader>
          <CardContent>
            <ol className="list-decimal list-inside space-y-2 text-sm text-slate-700">
              <li>Create a <code className="bg-slate-100 px-2 py-1 rounded">paas.yaml</code> file with your application configuration</li>
              <li>Upload, paste or generate its content below, and download the result</li>
              <li>Run <code className="bg-slate-100 px-2 py-1 rounded">shipyard deploy</code> in the folder of the file: the dashboard does not deploy by itself</li>
              <li>Monitor your application from the Applications page</li>
            </ol>
          </CardContent>
        </Card>

        {/* Upload Form */}
        <Card>
          <CardHeader>
            <CardTitle>Upload Configuration</CardTitle>
            <CardDescription>
              Upload your paas.yaml file or paste the content below
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-6">
            {/* File Upload */}
            <div>
              <label className="block text-sm font-medium text-slate-700 mb-3">
                Upload paas.yaml file
              </label>
              <div className="flex items-center gap-4">
                <input
                  type="file"
                  accept=".yaml,.yml"
                  onChange={handleFileUpload}
                  className="hidden"
                  id="yaml-file"
                />
                <Button
                  variant="outline"
                  onClick={() => document.getElementById('yaml-file')?.click()}
                  className="gap-2"
                >
                  <Upload className="w-4 h-4" />
                  Choose File
                </Button>
                {fileName && (
                  <div className="flex items-center gap-2 text-sm text-slate-600">
                    <FileText className="w-4 h-4" />
                    <span>{fileName}</span>
                  </div>
                )}
              </div>
            </div>

            <div className="relative">
              <div className="absolute inset-0 flex items-center">
                <span className="w-full border-t" />
              </div>
              <div className="relative flex justify-center text-xs uppercase">
                <span className="bg-white px-2 text-slate-500">Or paste content</span>
              </div>
            </div>

            {/* YAML Content */}
            <div>
              <label className="block text-sm font-medium text-slate-700 mb-3">
                paas.yaml content
              </label>
              <textarea
                value={yamlContent}
                onChange={(e) => {
                  setYamlContent(e.target.value)
                }}
                placeholder={`# Example paas.yaml
app:
  name: my-app
  image: nginx:latest
  port: 80

service:
  type: ClusterIP

resources:
  cpu: 100m
  memory: 128Mi

scaling:
  min: 1
  max: 10
  target_cpu: 70`}
                className="w-full h-96 p-4 font-mono text-sm border rounded-md bg-slate-50 focus:outline-none focus:ring-2 focus:ring-blue-500"
              />
              <p className="text-xs text-slate-500 mt-2">
                {yamlContent.split('\n').length} lines
              </p>
            </div>

            <div className="flex items-center justify-between pt-4 border-t">
              <Button
                variant="outline"
                onClick={() => {
                  setYamlContent('')
                  setFileName('')
                }}
              >
                Clear
              </Button>
              <Button onClick={handleDownload} disabled={!yamlContent.trim()} className="gap-2">
                <Download className="w-4 h-4" />
                Download paas.yaml
              </Button>
            </div>

            <div>
              <p className="text-sm font-medium text-slate-700 mb-3">
                Then run this in the folder of the file
              </p>
              <pre className="bg-slate-900 text-slate-100 p-4 rounded-lg text-sm select-all">shipyard deploy</pre>
            </div>
          </CardContent>
        </Card>

        {/* Example Configuration */}
        <Card className="mt-8">
          <CardHeader>
            <CardTitle>Example Configuration</CardTitle>
            <CardDescription>A complete paas.yaml example</CardDescription>
          </CardHeader>
          <CardContent>
            <pre className="bg-slate-900 text-slate-100 p-4 rounded-lg text-xs overflow-x-auto">
{`# Shipyard Application Configuration
app:
  name: my-web-app
  image: docker.io/nginx:latest
  port: 80
  namespace: production

service:
  type: NodePort
  externalPort: 30080

cicd:
  enabled: true

resources:
  cpu: 200m
  memory: 256Mi

scaling:
  min: 2
  max: 10
  target_cpu: 70

env:
  NODE_ENV: "production"
  API_URL: "https://api.example.com"

domains:
  - myapp.example.com
  - www.myapp.example.com

health:
  liveness:
    path: /health
  readiness:
    path: /ready`}
            </pre>
            <div className="mt-4 flex gap-2">
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  const exampleYaml = `# Shipyard Application Configuration
app:
  name: my-web-app
  image: docker.io/nginx:latest
  port: 80
  namespace: production

service:
  type: NodePort
  externalPort: 30080

cicd:
  enabled: true

resources:
  cpu: 200m
  memory: 256Mi

scaling:
  min: 2
  max: 10
  target_cpu: 70

env:
  NODE_ENV: "production"
  API_URL: "https://api.example.com"

domains:
  - myapp.example.com
  - www.myapp.example.com

health:
  liveness:
    path: /health
  readiness:
    path: /ready`
                  setYamlContent(exampleYaml)
                  setFileName('example.yaml')
                }}
              >
                Use this example
              </Button>
              <Dialog>
                <DialogTrigger asChild>
                  <Button variant="outline" size="sm">
                    YAML Generator
                  </Button>
                </DialogTrigger>
                <DialogContent className="max-w-7xl max-h-[90vh] overflow-y-auto">
                  <DialogHeader>
                    <DialogTitle>YAML Generator</DialogTitle>
                    <DialogDescription>
                      Generate your paas.yaml configuration using a guided form
                    </DialogDescription>
                  </DialogHeader>
                  <YamlGenerator onGenerate={(yaml) => {
                    setYamlContent(yaml)
                    setFileName('generated-paas.yaml')
                  }} />
                </DialogContent>
              </Dialog>
            </div>
          </CardContent>
        </Card>
      </main>
    </div>
  )
}
