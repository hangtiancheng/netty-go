import { spawn } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { chmod, mkdir, mkdtemp, rm } from 'node:fs/promises'
import { createConnection } from 'node:net'
import { join, resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'

const root = resolve(import.meta.dirname, '..')
const suite = join(root, 'ws/autobahn')
const image = process.env.AUTOBAHN_IMAGE || 'crossbario/autobahn-testsuite'
const go = process.env.GO || 'go'
const stop = new AbortController()

type Options = { capture?: boolean, env?: NodeJS.ProcessEnv, cleanup?: boolean }

function run(command: string, args: string[], options: Options = {}): Promise<string> {
  if (!options.cleanup) stop.signal.throwIfAborted()
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, {
      cwd: root,
      env: { ...process.env, ...options.env },
      stdio: options.capture ? ['ignore', 'pipe', 'inherit'] : 'inherit',
      signal: options.cleanup ? undefined : stop.signal,
    })
    let output = ''
    child.stdout?.setEncoding('utf8').on('data', chunk => { output += chunk })
    child.on('error', reject)
    child.on('close', (code, signal) => {
      if (code === 0) resolve(output.trim())
      else reject(new Error(`${command} ${args[0]} exited with ${signal ?? code}`))
    })
  })
}

function clientEndpointReady(): Promise<boolean> {
  return new Promise(resolve => {
    const socket = createConnection(9001, '127.0.0.1')
    function finish(ready: boolean) {
      socket.destroy()
      resolve(ready)
    }
    socket.setTimeout(500, () => finish(false))
    socket.once('error', () => finish(false))
    socket.once('connect', () => finish(true))
  })
}

async function waitForServer(name: string, mode: string) {
  const deadline = Date.now() + 15_000
  while (Date.now() < deadline) {
    const running = await run('docker', ['inspect', '-f', '{{.State.Running}}', name], { capture: true })
    if (running !== 'true') break
    if (mode === 'client') {
      if (await clientEndpointReady()) return
    } else {
      const logs = await run('docker', ['logs', name], { capture: true })
      if (logs.includes('Autobahn listeners ready')) return
    }
    await delay(200, undefined, { signal: stop.signal })
  }
  await run('docker', ['logs', '--tail', '30', name])
  throw new Error('Autobahn server did not become ready')
}

async function main(mode: string) {
  if (mode !== 'client' && mode !== 'server') {
    throw new Error('Usage: node scripts/autobahn.ts <server|client>')
  }
  const reports = join(suite, 'report')
  await mkdir(reports, { recursive: true })
  const out = await mkdtemp(join(reports, 'run-'))
  await chmod(out, 0o755)
  console.log('Report directory', out)
  const mounts = ['-v', `${suite}/config:/config:ro`, '-v', `${out}:/report`]
  const name = 'netty-' + randomUUID()
  const binary = join(out, 'server')
  const start = ['run', '-d', '--name', name]

  if (mode === 'server') {
    const arch = await run('docker', ['version', '--format', '{{.Server.Arch}}'], { capture: true })
    await run(go, ['build', '-o', binary, './ws/autobahn/server'], {
      env: { CGO_ENABLED: '0', GOOS: 'linux', GOARCH: arch },
    })
    start.push('-v', `${binary}:/autobahn-server:ro`, '--entrypoint', '/autobahn-server', image)
  } else {
    start.push(...mounts, '-p', '127.0.0.1:9001:9001', '--entrypoint', 'wstest', image,
      '-m', 'fuzzingserver', '-s', '/config/fuzzingserver.json')
  }

  const probe = name + '-probe'
  let probeRunning = false
  let started = false
  try {
    await run('docker', start)
    started = true
    await waitForServer(name, mode)
    if (mode === 'server') {
      // Share loopback without exposing the Go listeners on the host.
      probeRunning = true
      await run('docker', ['run', '--rm', '--name', probe, '--network', 'container:' + name, ...mounts,
        '--entrypoint', 'wstest', image, '-m', 'fuzzingclient', '-s', '/config/fuzzingclient.json'])
      probeRunning = false
    } else {
      await run(go, ['run', './ws/autobahn/client'])
    }
  } finally {
    try {
      if (started || stop.signal.aborted) {
        const names = probeRunning && stop.signal.aborted ? [probe, name] : [name]
        await run('docker', ['rm', '-f', ...names], { cleanup: true })
      }
    } finally {
      if (mode === 'server') await rm(binary, { force: true })
    }
  }
  const index = join(out, mode === 'client' ? 'clients/index.json' : 'index.json')
  await run(go, ['run', './ws/autobahn/reporter', index])
}

for (const signal of ['SIGINT', 'SIGTERM'] as const) {
  process.once(signal, () => {
    process.exitCode = signal === 'SIGINT' ? 130 : 143
    stop.abort()
  })
}

try {
  await main(process.argv[2])
} catch (error) {
  console.error(error instanceof Error ? error.message : error)
  process.exitCode ??= 1
}
