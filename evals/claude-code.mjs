// Development only: answers the eval requests with the Claude Code CLI that is
// signed in on this machine, so prompts can be tried without an API key.
//
// Usage: node evals/claude-code.mjs requests.json > answers.json
//
// The app never uses this. Claude Code adds its own layer around the model, so
// the results are close to those of the Claude API, but they do not replace a
// run with an API key.

import { spawn } from 'node:child_process'
import { mkdtemp, readFile, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const MODEL = process.env.ANTHROPIC_MODEL || 'claude-opus-5-6'
const CLAUDE = process.env.CLAUDE_BIN || 'claude'
const PARALLEL = 3
const TIMEOUT_MS = 180_000

const requests = JSON.parse(await readFile(process.argv[2], 'utf8'))
// An empty folder, so no CLAUDE.md or project settings reach the model.
const folder = await mkdtemp(join(tmpdir(), 'eval-'))
const answers = {}
const models = new Set()

const waiting = [...requests]
await Promise.all(
  Array.from({ length: PARALLEL }, async () => {
    for (let request = waiting.shift(); request; request = waiting.shift()) {
      console.error('asking', request.id)
      answers[request.id] = await ask(request.prompt)
    }
  }),
)
await rm(folder, { recursive: true })
console.log(JSON.stringify({ model: `${[...models].join(', ') || MODEL} through Claude Code`, answers }, null, 2))

async function ask({ system, input, schema }) {
  let output
  try {
    output = JSON.parse(await runClaude(system, input, schema))
  } catch (error) {
    return { error: `Claude Code failed: ${error.message}` }
  }
  // Claude Code can bring in another model by itself, so note who answered what.
  const used = Object.keys(output.modelUsage ?? {})
  for (const name of used) models.add(name)
  const model = used.join(', ')
  if (output.stop_reason === 'refusal') return { model, refused: true }
  if (output.is_error || !output.structured_output) {
    return { model, error: `no structured answer: ${output.result ?? output.subtype}` }
  }
  return { model, text: JSON.stringify(output.structured_output) }
}

function runClaude(system, input, schema) {
  const args = [
    '--print',
    ...['--model', MODEL],
    ...['--effort', 'medium'], // as in the app
    ...['--system-prompt', system],
    ...['--json-schema', JSON.stringify(schema)],
    ...['--output-format', 'json'],
    ...['--tools', ''],
    ...['--setting-sources', ''],
    '--strict-mcp-config',
    '--disable-slash-commands',
    '--no-session-persistence',
  ]
  // With a key in the environment, Claude Code would use the API instead.
  const { ANTHROPIC_API_KEY, ...env } = process.env
  return new Promise((resolve, reject) => {
    const child = spawn(CLAUDE, args, { cwd: folder, env, timeout: TIMEOUT_MS })
    let stdout = ''
    let stderr = ''
    child.stdout.on('data', (chunk) => (stdout += chunk))
    child.stderr.on('data', (chunk) => (stderr += chunk))
    child.on('error', reject)
    child.on('close', (code) => (stdout ? resolve(stdout) : reject(new Error(stderr.trim() || `exit code ${code}`))))
    // The brief goes through standard input and never into a command line.
    child.stdin.end(input)
  })
}
