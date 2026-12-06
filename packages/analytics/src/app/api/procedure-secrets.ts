import { createServerFn } from '@tanstack/react-start'
import {
  procedureSlug,
  setupVersion,
} from '@/features/manage-procedure-secrets'
import { readSecretSetup } from './procedure-secrets.server'

export const loadSecretSetup = createServerFn()
  .validator((data: { slug?: string; version?: string }) => ({
    slug: procedureSlug(data?.slug) ?? '',
    version: setupVersion(data?.version),
  }))
  .handler(({ data }) => readSecretSetup(data.slug, data.version))
