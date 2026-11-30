export const maxSourceBytes = 1024 * 1024

export type Candidate = { version_id: string; content_digest: string }

export const publicationErrorText = {
  forbidden:
    'Your Analytics session cannot publish candidates. Sign in with an authorized account.',
  too_large: 'Source must be at most 1 MiB.',
  invalid_source: 'Review the source, then try publishing again.',
  missing_parent: 'The parent version could not be found.',
  conflict: 'Core could not create the candidate from this parent.',
  unavailable: 'Could not confirm publication with Core. Try publishing again.',
}

export type PublicationError = keyof typeof publicationErrorText
