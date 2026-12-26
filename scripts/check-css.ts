import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'

const input = 'examples/chat_server/input.css'
const output = 'examples/chat_server/chat.css'
const css = execFileSync('tailwindcss', ['-i', input, '--minify'], {
  stdio: ['ignore', 'pipe', 'inherit'],
})

// The CLI appends a newline only when stdout is the destination.
if (css.toString().trimEnd() !== readFileSync(output, 'utf8').trimEnd()) {
  console.error(`${output} is stale. Run pnpm run css to regenerate it.`)
  process.exitCode = 1
}
