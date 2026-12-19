/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const styles = readFileSync(resolve(process.cwd(), 'src/styles.css'), 'utf8')

describe('shared design system import', () => {
  it('imports the canonical sheet before SPA styles', () => {
    expect(
      styles
        .trimStart()
        .startsWith("@import '../../internal/publicsite/assets/design-system.css';"),
    ).toBe(true)
  })

  it('does not redeclare shared core tokens', () => {
    expect(styles).not.toMatch(
      /--(?:ink|muted|line|paper|accent-dark|accent|card|error|ok|success|warning|focus-ring)\s*:/,
    )
  })
})
