export interface PaasForm {
  name: string
  image: string
  port: string
  namespace: string
  cicd: boolean
  nodePort: boolean
  externalPort: string
  cpu: string
  memory: string
  min: string
  max: string
  targetCpu: string
  health: boolean
  liveness: string
  readiness: string
  env: { key: string; value: string }[]
  domains: string[]
}

export const initialForm: PaasForm = {
  name: 'my-app', image: 'nginx:latest', port: '80', namespace: '', cicd: false, nodePort: false, externalPort: '30080',
  cpu: '100m', memory: '128Mi', min: '1', max: '10', targetCpu: '70', health: false, liveness: '/health', readiness: '/ready',
  env: [], domains: [],
}

export const exampleYaml = `app:
  name: my-web-app
  image: nginx:latest
  port: 80
  namespace: production

service:
  type: ClusterIP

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
    path: /ready
`

// YAML reads bare words such as "yes", "null" or "1.0" as other types than text
const text = (value: string) => (/^([a-z/][\w./:@-]*|\d+(m|[KMG]i?))$/i.test(value) && !/^(true|false|yes|no|on|off|null|y|n)$/i.test(value) && !value.endsWith(':') ? value : JSON.stringify(value))

export function toYaml(form: PaasForm) {
  const sections = [
    ['app:', `  name: ${text(form.name)}`, `  image: ${text(form.image)}`, `  port: ${form.port}`, form.namespace && `  namespace: ${text(form.namespace)}`],
    ['service:', `  type: ${form.nodePort ? 'NodePort' : 'ClusterIP'}`, form.nodePort && `  externalPort: ${form.externalPort}`],
    form.cicd && ['cicd:', '  enabled: true'],
    ['resources:', `  cpu: ${text(form.cpu)}`, `  memory: ${text(form.memory)}`],
    ['scaling:', `  min: ${form.min}`, `  max: ${form.max}`, `  target_cpu: ${form.targetCpu}`],
    ['env:', ...mergeEnv([], form.env).map(({ key, value }) => `  ${text(key)}: ${JSON.stringify(value)}`)],
    ['domains:', ...form.domains.filter(Boolean).map((domain) => `  - ${text(domain)}`)],
    form.health && ['health:', '  liveness:', `    path: ${text(form.liveness)}`, '  readiness:', `    path: ${text(form.readiness)}`],
  ]
  return sections
    .filter((section): section is string[] => Array.isArray(section) && section.length > 1)
    .map((section) => section.filter(Boolean).join('\n'))
    .join('\n\n') + '\n'
}

const isDnsName = (value: string) => value.length <= 63 && /^[a-z]([a-z0-9-]*[a-z0-9])?$/.test(value)
const isBetween = (value: string, min: number, max: number) => /^\d+$/.test(value) && Number(value) >= min && Number(value) <= max

// formErrors repeats the most common checks of `shipyard deploy`, which stays the judge.
export function formErrors(form: PaasForm): Partial<Record<keyof PaasForm, string>> {
  const errors: Partial<Record<keyof PaasForm, string>> = {}
  const dns = 'Lowercase letters, digits and hyphens, starting with a letter'
  if (!isDnsName(form.name)) errors.name = dns
  if (form.namespace && !isDnsName(form.namespace)) errors.namespace = dns
  if (!form.image || /\s/.test(form.image)) errors.image = 'For example nginx:latest'
  if (!isBetween(form.port, 1, 65535)) errors.port = 'Between 1 and 65535'
  if (form.nodePort && !isBetween(form.externalPort, 30000, 32767)) errors.externalPort = 'Between 30000 and 32767'
  if (!/^\d+(\.\d+)?m?$/.test(form.cpu)) errors.cpu = 'For example 250m or 1'
  if (!/^\d+(\.\d+)?(Ki|Mi|Gi|K|M|G)?$/.test(form.memory)) errors.memory = 'For example 256Mi or 1Gi'
  if (!isBetween(form.min, 1, 1000)) errors.min = 'At least 1'
  if (!isBetween(form.max, Math.max(1, Number(form.min) || 1), 1000)) errors.max = 'At least the minimum'
  if (!isBetween(form.targetCpu, 1, 100)) errors.targetCpu = 'Between 1 and 100'
  if (form.health && !form.liveness.startsWith('/')) errors.liveness = 'Starts with /'
  if (form.health && !form.readiness.startsWith('/')) errors.readiness = 'Starts with /'
  return errors
}

export function parseEnvFile(content: string) {
  return content.split(/\r?\n/)
    .map((line) => line.trim().replace(/^export\s+/, ''))
    .filter((line) => line && !line.startsWith('#') && line.includes('='))
    .map((line) => {
      const separator = line.indexOf('=')
      const value = line.slice(separator + 1).trim()
      return { key: line.slice(0, separator).trim(), value: /^(["']).*\1$/.test(value) ? value.slice(1, -1) : value }
    })
}

// mergeEnv keeps the last value of each name: YAML refuses the same key twice
export function mergeEnv(current: PaasForm['env'], added: PaasForm['env']) {
  return [...new Map([...current, ...added].filter(({ key }) => key).map((variable) => [variable.key, variable] as const)).values()]
}

export function download(content: string) {
  const url = URL.createObjectURL(new Blob([content], { type: 'application/yaml' }))
  const link = document.createElement('a')
  link.href = url
  link.download = 'paas.yaml'
  link.click()
  URL.revokeObjectURL(url)
}
