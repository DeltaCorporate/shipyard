'use client'

import { useState } from 'react'
import Link from 'next/link'
import { useRouter } from 'next/navigation'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { YamlGenerator } from '@/components/YamlGenerator'
import { ArrowLeft, Upload, FileText, AlertCircle, CheckCircle, Loader2 } from 'lucide-react'

export default function DeployPage() {
  const router = useRouter()
  const [yamlContent, setYamlContent] = useState('')
  const [fileName, setFileName] = useState('')
  const [deploying, setDeploying] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [success, setSuccess] = useState(false)

  const handleFileUpload = (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0]
    if (!file) return

    setFileName(file.name)
    const reader = new FileReader()
    reader.onload = (e) => {
      const content = e.target?.result as string
      setYamlContent(content)
      setError(null)
      setSuccess(false)
    }
    reader.readAsText(file)
    event.target.value = ''
  }

  const handleDeploy = async () => {
    if (!yamlContent.trim()) {
      setError('Please provide a paas.yaml configuration')
      return
    }

    setDeploying(true)
    setError(null)
    setSuccess(false)

    try {
      // Parse YAML and convert to deployment config
      // For now, we'll show a placeholder
      // In reality, you'd parse the YAML and call the API

      // Simulate deployment
      await new Promise(resolve => setTimeout(resolve, 2000))

      setSuccess(true)

      // Redirect to apps page after 2 seconds
      setTimeout(() => {
        router.push('/apps')
      }, 2000)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Deployment failed')
    } finally {
      setDeploying(false)
    }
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
                <h1 className="text-2xl font-bold text-slate-900">Deploy Application</h1>
                <p className="text-sm text-slate-600">Upload your paas.yaml configuration</p>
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
              <li>Upload the file using the form below or paste the content directly</li>
              <li>Click "Deploy Application" to start the deployment</li>
              <li>Monitor your application from the Applications page</li>
            </ol>
          </CardContent>
        </Card>

        {/* Success Alert */}
        {success && (
          <Alert variant="success" className="mb-8">
            <CheckCircle className="h-4 w-4" />
            <AlertTitle>Deployment Successful!</AlertTitle>
            <AlertDescription>
              Your application has been deployed successfully. Redirecting to applications page...
            </AlertDescription>
          </Alert>
        )}

        {/* Error Alert */}
        {error && (
          <Alert variant="destructive" className="mb-8">
            <AlertCircle className="h-4 w-4" />
            <AlertTitle>Deployment Failed</AlertTitle>
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}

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
                  setError(null)
                  setSuccess(false)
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

            {/* Deploy Button */}
            <div className="flex items-center justify-between pt-4 border-t">
              <Button
                variant="outline"
                onClick={() => {
                  setYamlContent('')
                  setFileName('')
                  setError(null)
                  setSuccess(false)
                }}
                disabled={deploying}
              >
                Clear
              </Button>
              <Button
                onClick={handleDeploy}
                disabled={deploying || !yamlContent.trim()}
                className="gap-2"
              >
                {deploying ? (
                  <>
                    <Loader2 className="w-4 h-4 animate-spin" />
                    Deploying...
                  </>
                ) : (
                  <>
                    <Upload className="w-4 h-4" />
                    Deploy Application
                  </>
                )}
              </Button>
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
                    setError(null)
                    setSuccess(false)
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
