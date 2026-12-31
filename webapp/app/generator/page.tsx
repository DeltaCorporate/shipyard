import { PageHeader } from '@/components/common'
import { PaasGenerator } from '@/components/PaasGenerator'

export default function GeneratorPage() {
  return (
    <>
      <PageHeader title="paas.yaml generator" detail="Describe the application, then deploy the file with the CLI" />
      <PaasGenerator />
    </>
  )
}
