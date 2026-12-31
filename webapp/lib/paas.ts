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
const text = (value: string) => (/^([a-z/][\w./:@-]*|\d+(m|[KMG]i|[MG]))$/i.test(value) && !/^(true|false|yes|no|on|off|null|y|n)$/i.test(value) && !value.endsWith(':') ? value : JSON.stringify(value))

// YAML reads 0100 as an octal number, which is 64
const number = (value: string) => (/^\d+$/.test(value) ? String(Number(value)) : value)

export function toYaml(form: PaasForm) {
  const sections = [
    ['app:', `  name: ${text(form.name)}`, `  image: ${text(form.image)}`, `  port: ${number(form.port)}`, form.namespace && `  namespace: ${text(form.namespace)}`],
    ['service:', `  type: ${form.nodePort ? 'NodePort' : 'ClusterIP'}`, form.nodePort && `  externalPort: ${number(form.externalPort)}`],
    form.cicd && ['cicd:', '  enabled: true'],
    ['resources:', `  cpu: ${text(form.cpu)}`, `  memory: ${text(form.memory)}`],
    ['scaling:', `  min: ${number(form.min)}`, `  max: ${number(form.max)}`, `  target_cpu: ${number(form.targetCpu)}`],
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
  if (!form.image || /[\s"]/.test(form.image)) errors.image = 'For example nginx:latest'
  if (!isBetween(form.port, 1, 65535)) errors.port = 'Between 1 and 65535'
  if (form.nodePort && !isBetween(form.externalPort, 30000, 32767)) errors.externalPort = 'Between 30000 and 32767'
  if (!/^\d+(\.\d+)?m?$/.test(form.cpu) || !(parseFloat(form.cpu) > 0)) errors.cpu = 'For example 250m or 1'
  if (!/^\d+(\.\d+)?(Ki|Mi|Gi|k|M|G)?$/.test(form.memory) || !(parseFloat(form.memory) > 0)) errors.memory = 'For example 256Mi or 1Gi'
  if (!isBetween(form.min, 1, 1000)) errors.min = 'At least 1'
  if (!isBetween(form.max, Math.max(1, Number(form.min) || 1), 1000)) errors.max = 'At least the minimum'
  if (!isBetween(form.targetCpu, 1, 100)) errors.targetCpu = 'Between 1 and 100'
  if (form.health && !form.liveness.startsWith('/')) errors.liveness = 'Starts with /'
  if (form.health && !form.readiness.startsWith('/')) errors.readiness = 'Starts with /'
  const domains = form.domains.filter(Boolean)
  if (domains.some((domain) => !isHostname(domain))) errors.domains = 'For example app.example.com, in lowercase and without https://'
  else if (new Set(domains).size < domains.length) errors.domains = 'The same domain is there twice'
  if (form.env.some(({ key }) => key && !isVariableName(key))) errors.env = 'Names have letters, digits, hyphens, underscores and dots, and do not start with a digit'
  return errors
}

export const isHostname = (value: string) =>
  value.length <= 253 && /^(\*\.)?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$/.test(value) && !/^[\d.]+$/.test(value)
export const isVariableName = (value: string) => /^[-._a-zA-Z][-._a-zA-Z0-9]*$/.test(value) && !/^\.\.?$/.test(value)

// cleanDomain accepts an address copied from a browser
export const cleanDomain = (value: string) => value.trim().toLowerCase().replace(/^https?:\/\//, '').replace(/[/:].*$/, '')

// parseEnvFile reads quoted values, which can have several lines, and leaves out comments.
export function parseEnvFile(content: string) {
  const line = /^[ \t]*(?:export[ \t]+)?([^\s=#][^=\n]*)=[ \t]*(?:"((?:\\[^]|[^"\\])*)"(?=[ \t]*(?:#.*)?$)|'([^']*)'(?=[ \t]*(?:#.*)?$)|(.*))/gm
  return [...content.replace(/\r\n?/g, '\n').matchAll(line)].map(([, key, double, single, bare]) => ({
    key: key.trim(),
    value: double?.replace(/\\([nrt"\\])/g, (_, c: string) => ({ n: '\n', r: '\r', t: '\t' })[c] ?? c)
      ?? single ?? bare.replace(/(^|\s)#.*$/, '').trim(),
  }))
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
