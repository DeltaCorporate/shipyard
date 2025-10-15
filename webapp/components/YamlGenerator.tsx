'use client'

import { useState, useEffect } from 'react'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Plus, Upload, Trash2, Copy, Download } from 'lucide-react'

interface PaasConfig {
  name: string
  image: string
  port: number
  namespace?: string
  service: {
    exposePublic: boolean
    type: 'ClusterIP' | 'NodePort'
    externalPort?: number
  }
  cicd: {
    enabled: boolean
    imageTag?: string
  }
  resources: {
    cpu: string
    memory: string
  }
  scaling: {
    min: number
    max: number
    targetCPU: number
  }
  env: Array<{key: string, value: string}>
  domains: Array<{hostname: string}>
  health: {
    enabled: boolean
    liveness: {
      path: string
    }
    readiness: {
      path: string
    }
  }
}

interface YamlGeneratorProps {
  onGenerate: (yaml: string) => void
}

export function YamlGenerator({ onGenerate }: YamlGeneratorProps) {
  const [config, setConfig] = useState<PaasConfig>({
    name: 'my-app',
    image: 'nginx:latest',
    port: 3000,
    service: {
      exposePublic: false,
      type: 'ClusterIP'
    },
    cicd: {
      enabled: false,
      imageTag: '${IMAGE_TAG}'
    },
    resources: {
      cpu: '100m',
      memory: '128Mi'
    },
    scaling: {
      min: 1,
      max: 10,
      targetCPU: 70
    },
    env: [],
    domains: [],
    health: {
      enabled: false,
      liveness: {
        path: '/health'
      },
      readiness: {
        path: '/ready'
      }
    }
  })

  const [selectedRegistry, setSelectedRegistry] = useState('')
  const [imageName, setImageName] = useState('')
  const [generatedYaml, setGeneratedYaml] = useState('')
  const [nameValidation, setNameValidation] = useState<{isValid: boolean, suggestion?: string, message?: string}>({isValid: true})

  const registries = {
    'ghcr.io': 'GitHub Container Registry',
    'docker.io': 'Docker Hub',
    'gcr.io': 'Google Container Registry',
    'registry.gitlab.com': 'GitLab Container Registry',
    'custom': 'Custom Registry'
  }

  const generateYaml = () => {
    if (!config.name || !config.image) return ''

    let yaml = `# Shipyard Application Configuration
# Generated automatically

app:
  name: ${config.name}
  image: ${config.image}
  port: ${config.port}${config.namespace ? `
  namespace: ${config.namespace}` : ''}

service:
  type: ${config.service.type}`

    if (config.cicd.enabled) {
      yaml += `

cicd:
  enabled: true`
      if (config.cicd.imageTag && config.cicd.imageTag !== '${IMAGE_TAG}') {
        yaml += `
  image_tag: "${config.cicd.imageTag}"`
      }
    }

    if (config.service.type === 'NodePort' && config.service.externalPort) {
      yaml += `
  externalPort: ${config.service.externalPort}`
    }

    yaml += `

resources:
  cpu: ${config.resources.cpu}
  memory: ${config.resources.memory}

scaling:
  min: ${config.scaling.min}
  max: ${config.scaling.max}
  target_cpu: ${config.scaling.targetCPU}`

    if (config.env.length > 0) {
      yaml += `

env:`
      config.env.forEach(envVar => {
        if (envVar.key && envVar.value) {
          yaml += `
  ${envVar.key}: "${envVar.value}"`
        }
      })
    }

    if (config.domains.length > 0) {
      yaml += `

domains:`
      config.domains.forEach(domain => {
        if (domain.hostname) {
          yaml += `
  - ${domain.hostname}`
        }
      })
    }

    if (config.health.enabled) {
      yaml += `

health:
  liveness:
    path: ${config.health.liveness.path}
  readiness:
    path: ${config.health.readiness.path}`
    }

    return yaml
  }

  useEffect(() => {
    const yaml = generateYaml()
    setGeneratedYaml(yaml)
  }, [config])

  const validateDNSName = (name: string) => {
    if (!name) return { isValid: true }

    const isValid = /^[a-z]([a-z0-9-]*[a-z0-9])?$/.test(name)

    if (isValid) {
      return { isValid: true }
    }

    let suggestion = name.toLowerCase()
      .replace(/_/g, '-')
      .replace(/[^a-z0-9-]/g, '')

    if (suggestion && suggestion[0] >= '0' && suggestion[0] <= '9') {
      suggestion = 'app-' + suggestion
    }

    suggestion = suggestion.replace(/^-+|-+$/g, '')

    if (!suggestion) {
      suggestion = 'my-app'
    }

    return {
      isValid: false,
      suggestion,
      message: `Invalid name. DNS rules: lowercase letters, numbers and hyphens (-), must start with a letter.`
    }
  }

  const updateImageFromRegistry = () => {
    if (selectedRegistry && imageName) {
      let fullImage = ''
      if (selectedRegistry === 'custom') {
        fullImage = imageName
      } else if (selectedRegistry === 'docker.io') {
        fullImage = imageName
      } else {
        fullImage = `${selectedRegistry}/${imageName}`
      }
      setConfig({...config, image: fullImage})
    }
  }

  const addEnvVar = () => {
    setConfig({...config, env: [...config.env, {key: '', value: ''}]})
  }

  const updateEnvVar = (index: number, field: 'key' | 'value', value: string) => {
    const newEnv = [...config.env]
    newEnv[index][field] = value
    setConfig({...config, env: newEnv})
  }

  const removeEnvVar = (index: number) => {
    setConfig({...config, env: config.env.filter((_, i) => i !== index)})
  }

  const addDomain = () => {
    setConfig({...config, domains: [...config.domains, {hostname: ''}]})
  }

  const updateDomain = (index: number, hostname: string) => {
    const newDomains = [...config.domains]
    newDomains[index].hostname = hostname
    setConfig({...config, domains: newDomains})
  }

  const removeDomain = (index: number) => {
    setConfig({...config, domains: config.domains.filter((_, i) => i !== index)})
  }

  const handleEnvFileUpload = (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0]
    if (!file) return

    const reader = new FileReader()
    reader.onload = (e) => {
      const content = e.target?.result as string
      const envVars = content.split('\n')
        .filter(line => line.trim() && !line.startsWith('#') && line.includes('='))
        .map(line => {
          const [key, ...valueParts] = line.split('=')
          return {
            key: key.trim(),
            value: valueParts.join('=').trim().replace(/^["']|["']$/g, '')
          }
        })
      setConfig({...config, env: [...config.env, ...envVars]})
    }
    reader.readAsText(file)

    event.target.value = ''
  }

  const copyToClipboard = async () => {
    try {
      await navigator.clipboard.writeText(generatedYaml)
      alert('paas.yaml copied to clipboard!')
    } catch (err) {
      console.error('Copy error:', err)
    }
  }

  const handleUseYaml = () => {
    onGenerate(generatedYaml)
  }

  return (
    <div className="grid grid-cols-1 lg:grid-cols-2 gap-6 max-h-[80vh] overflow-y-auto">
      {/* Left Column - Configuration Form */}
      <div className="space-y-6">
        {/* Basic Info */}
        <Card>
          <CardHeader>
            <CardTitle className="text-lg">Application Info</CardTitle>
            <CardDescription>Basic configuration for your application</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div>
              <Label htmlFor="app-name">Application Name *</Label>
              <Input
                id="app-name"
                value={config.name}
                onChange={(e) => {
                  const validation = validateDNSName(e.target.value)
                  setNameValidation(validation)
                  setConfig({...config, name: e.target.value})
                }}
                className={!nameValidation.isValid ? 'border-red-500' : ''}
              />
              {!nameValidation.isValid && (
                <div className="text-xs text-red-600 mt-1">
                  <p>{nameValidation.message}</p>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="text-xs h-6 px-2 mt-1"
                    onClick={() => {
                      if (nameValidation.suggestion) {
                        setConfig({...config, name: nameValidation.suggestion})
                        setNameValidation({isValid: true})
                      }
                    }}
                  >
                    Use: {nameValidation.suggestion}
                  </Button>
                </div>
              )}
            </div>

            <div>
              <Label htmlFor="namespace">Namespace (optional)</Label>
              <Input
                id="namespace"
                value={config.namespace || ''}
                onChange={(e) => setConfig({...config, namespace: e.target.value || undefined})}
                placeholder="default"
              />
            </div>

            <div>
              <Label htmlFor="port">Application Port *</Label>
              <Input
                id="port"
                type="number"
                value={config.port}
                onChange={(e) => setConfig({...config, port: parseInt(e.target.value) || 3000})}
              />
            </div>
          </CardContent>
        </Card>

        {/* Docker Image */}
        <Card>
          <CardHeader>
            <CardTitle className="text-lg">Docker Image</CardTitle>
            <CardDescription>Specify your container image</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div>
              <Label htmlFor="registry">Registry</Label>
              <Select value={selectedRegistry} onValueChange={(value) => {
                setSelectedRegistry(value)
                updateImageFromRegistry()
              }}>
                <SelectTrigger id="registry">
                  <SelectValue placeholder="Select registry" />
                </SelectTrigger>
                <SelectContent>
                  {Object.entries(registries).map(([key, label]) => (
                    <SelectItem key={key} value={key}>{label}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div>
              <Label htmlFor="image-name">Image Name</Label>
              <Input
                id="image-name"
                value={imageName}
                onChange={(e) => setImageName(e.target.value)}
                onBlur={updateImageFromRegistry}
                placeholder="username/repo:tag or full image path"
              />
            </div>

            <div>
              <Label htmlFor="full-image">Full Image Path *</Label>
              <Input
                id="full-image"
                value={config.image}
                onChange={(e) => setConfig({...config, image: e.target.value})}
              />
            </div>
          </CardContent>
        </Card>

        {/* Resources */}
        <Card>
          <CardHeader>
            <CardTitle className="text-lg">Resources</CardTitle>
            <CardDescription>CPU and memory allocation</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="grid grid-cols-2 gap-4">
              <div>
                <Label htmlFor="cpu">CPU</Label>
                <Input
                  id="cpu"
                  value={config.resources.cpu}
                  onChange={(e) => setConfig({...config, resources: {...config.resources, cpu: e.target.value}})}
                  placeholder="100m"
                />
              </div>
              <div>
                <Label htmlFor="memory">Memory</Label>
                <Input
                  id="memory"
                  value={config.resources.memory}
                  onChange={(e) => setConfig({...config, resources: {...config.resources, memory: e.target.value}})}
                  placeholder="128Mi"
                />
              </div>
            </div>
          </CardContent>
        </Card>

        {/* Scaling */}
        <Card>
          <CardHeader>
            <CardTitle className="text-lg">Auto-scaling</CardTitle>
            <CardDescription>Horizontal pod autoscaling configuration</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="grid grid-cols-3 gap-4">
              <div>
                <Label htmlFor="min">Min Replicas</Label>
                <Input
                  id="min"
                  type="number"
                  value={config.scaling.min}
                  onChange={(e) => setConfig({...config, scaling: {...config.scaling, min: parseInt(e.target.value) || 1}})}
                />
              </div>
              <div>
                <Label htmlFor="max">Max Replicas</Label>
                <Input
                  id="max"
                  type="number"
                  value={config.scaling.max}
                  onChange={(e) => setConfig({...config, scaling: {...config.scaling, max: parseInt(e.target.value) || 10}})}
                />
              </div>
              <div>
                <Label htmlFor="target-cpu">Target CPU %</Label>
                <Input
                  id="target-cpu"
                  type="number"
                  value={config.scaling.targetCPU}
                  onChange={(e) => setConfig({...config, scaling: {...config.scaling, targetCPU: parseInt(e.target.value) || 70}})}
                />
              </div>
            </div>
          </CardContent>
        </Card>

        {/* Service */}
        <Card>
          <CardHeader>
            <CardTitle className="text-lg">Service</CardTitle>
            <CardDescription>Network configuration</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div>
              <Label htmlFor="service-type">Service Type</Label>
              <Select
                value={config.service.type}
                onValueChange={(value: 'ClusterIP' | 'NodePort') =>
                  setConfig({...config, service: {...config.service, type: value}})
                }
              >
                <SelectTrigger id="service-type">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="ClusterIP">ClusterIP (Internal)</SelectItem>
                  <SelectItem value="NodePort">NodePort (External)</SelectItem>
                </SelectContent>
              </Select>
            </div>

            {config.service.type === 'NodePort' && (
              <div>
                <Label htmlFor="external-port">External Port</Label>
                <Input
                  id="external-port"
                  type="number"
                  value={config.service.externalPort || ''}
                  onChange={(e) => setConfig({
                    ...config,
                    service: {...config.service, externalPort: parseInt(e.target.value) || undefined}
                  })}
                  placeholder="30000-32767"
                />
              </div>
            )}
          </CardContent>
        </Card>

        {/* Environment Variables */}
        <Card>
          <CardHeader>
            <div className="flex items-center justify-between">
              <div>
                <CardTitle className="text-lg">Environment Variables</CardTitle>
                <CardDescription>Configuration via environment</CardDescription>
              </div>
              <div className="flex gap-2">
                <input
                  type="file"
                  accept=".env"
                  onChange={handleEnvFileUpload}
                  className="hidden"
                  id="env-file"
                />
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => document.getElementById('env-file')?.click()}
                >
                  <Upload className="w-3 h-3 mr-1" />
                  Upload .env
                </Button>
                <Button size="sm" onClick={addEnvVar}>
                  <Plus className="w-3 h-3 mr-1" />
                  Add
                </Button>
              </div>
            </div>
          </CardHeader>
          <CardContent className="space-y-2">
            {config.env.map((envVar, idx) => (
              <div key={idx} className="flex gap-2">
                <Input
                  placeholder="KEY"
                  value={envVar.key}
                  onChange={(e) => updateEnvVar(idx, 'key', e.target.value)}
                  className="flex-1"
                />
                <Input
                  placeholder="value"
                  value={envVar.value}
                  onChange={(e) => updateEnvVar(idx, 'value', e.target.value)}
                  className="flex-1"
                />
                <Button size="icon" variant="ghost" onClick={() => removeEnvVar(idx)}>
                  <Trash2 className="w-4 h-4" />
                </Button>
              </div>
            ))}
            {config.env.length === 0 && (
              <p className="text-sm text-muted-foreground">No environment variables</p>
            )}
          </CardContent>
        </Card>

        {/* Domains */}
        <Card>
          <CardHeader>
            <div className="flex items-center justify-between">
              <div>
                <CardTitle className="text-lg">Domains</CardTitle>
                <CardDescription>Custom domains for your app</CardDescription>
              </div>
              <Button size="sm" onClick={addDomain}>
                <Plus className="w-3 h-3 mr-1" />
                Add
              </Button>
            </div>
          </CardHeader>
          <CardContent className="space-y-2">
            {config.domains.map((domain, idx) => (
              <div key={idx} className="flex gap-2">
                <Input
                  placeholder="app.example.com"
                  value={domain.hostname}
                  onChange={(e) => updateDomain(idx, e.target.value)}
                  className="flex-1"
                />
                <Button size="icon" variant="ghost" onClick={() => removeDomain(idx)}>
                  <Trash2 className="w-4 h-4" />
                </Button>
              </div>
            ))}
            {config.domains.length === 0 && (
              <p className="text-sm text-muted-foreground">No custom domains</p>
            )}
          </CardContent>
        </Card>

        {/* Health Checks */}
        <Card>
          <CardHeader>
            <CardTitle className="text-lg">Health Checks</CardTitle>
            <CardDescription>Configure liveness and readiness probes</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="flex items-center gap-2">
              <input
                type="checkbox"
                id="health-enabled"
                checked={config.health.enabled}
                onChange={(e) => setConfig({...config, health: {...config.health, enabled: e.target.checked}})}
                className="w-4 h-4"
              />
              <Label htmlFor="health-enabled" className="cursor-pointer">Enable health checks</Label>
            </div>

            {config.health.enabled && (
              <div className="space-y-3">
                <div>
                  <Label htmlFor="liveness-path">Liveness Probe Path</Label>
                  <Input
                    id="liveness-path"
                    value={config.health.liveness.path}
                    onChange={(e) => setConfig({
                      ...config,
                      health: {...config.health, liveness: {path: e.target.value}}
                    })}
                    placeholder="/health"
                  />
                </div>
                <div>
                  <Label htmlFor="readiness-path">Readiness Probe Path</Label>
                  <Input
                    id="readiness-path"
                    value={config.health.readiness.path}
                    onChange={(e) => setConfig({
                      ...config,
                      health: {...config.health, readiness: {path: e.target.value}}
                    })}
                    placeholder="/ready"
                  />
                </div>
              </div>
            )}
          </CardContent>
        </Card>

        {/* CI/CD */}
        <Card>
          <CardHeader>
            <CardTitle className="text-lg">CI/CD</CardTitle>
            <CardDescription>Continuous deployment configuration</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="flex items-center gap-2">
              <input
                type="checkbox"
                id="cicd-enabled"
                checked={config.cicd.enabled}
                onChange={(e) => setConfig({...config, cicd: {...config.cicd, enabled: e.target.checked}})}
                className="w-4 h-4"
              />
              <Label htmlFor="cicd-enabled" className="cursor-pointer">Enable CI/CD</Label>
            </div>

            {config.cicd.enabled && (
              <div>
                <Label htmlFor="image-tag">Image Tag Variable</Label>
                <Input
                  id="image-tag"
                  value={config.cicd.imageTag || ''}
                  onChange={(e) => setConfig({...config, cicd: {...config.cicd, imageTag: e.target.value}})}
                  placeholder="${IMAGE_TAG}"
                />
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      {/* Right Column - YAML Preview */}
      <div className="lg:sticky lg:top-6 lg:h-fit">
        <Card>
          <CardHeader>
            <CardTitle className="text-lg">Generated YAML</CardTitle>
            <CardDescription>Preview of your paas.yaml configuration</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <Textarea
              value={generatedYaml}
              readOnly
              className="font-mono text-xs h-[500px] bg-slate-950 text-slate-100"
            />
            <div className="flex gap-2">
              <Button onClick={copyToClipboard} variant="outline" size="sm" className="flex-1">
                <Copy className="w-3 h-3 mr-2" />
                Copy
              </Button>
              <Button onClick={handleUseYaml} size="sm" className="flex-1">
                <Download className="w-3 h-3 mr-2" />
                Use This YAML
              </Button>
            </div>
          </CardContent>
        </Card>
      </div>
    </div>
  )
}
