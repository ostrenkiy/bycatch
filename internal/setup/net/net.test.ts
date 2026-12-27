import { expect, mock, test } from 'claude-code/testing'

// Plays Claude Code and the program. Whether the line looks right needs a real session; when it is
// there, what it counts and where it leads is checked here.

const item = (id: string, title: string, more = {}) => ({ id, title, why: 'because of ' + id, kind: 'task', session: 'old', ...more })

const BAND = { plugin: 'bycatch', component: 'AbovePrompt', requestId: 'band', viewport: { columns: 120, rows: 40 }, props: {} } as const

// world answers every call of the line. `inbox` is what `bycatch sort --json` says.
function world(on: any, inbox: any) {
  const seen = { runs: [] as string[], prompts: [] as any[], saved: new Map<string, unknown>(), clock: mock.clock(on) }
  on('session.start', () => ({ cwd: '/work' }))
  on('command.register', () => ({ value: undefined }))
  on('store.get', (_: any, e: any) => ({ value: seen.saved.get(e.key) }))
  on('store.set', (_: any, e: any) => (seen.saved.set(e.key, e.value), { value: undefined }))
  on('ui.toast', () => ({ value: undefined }))
  on('tool.call', () => ({ result: 'ok' }))
  on('turn.complete', () => ({ text: '' }))
  on('prompt.submit', (_: any, e: any) => (seen.prompts.push(e), { text: e.text }))
  on('process.run', (_: any, e: any) => {
    if (inbox === null) return { deny: 'spawn ENOENT' }
    const out = typeof inbox === 'function' ? inbox() : inbox
    seen.runs.push(e.argv.slice(1).join(' '))
    return { value: { exitCode: out.error ? 1 : 0, stdout: JSON.stringify(out), stderr: '' } }
  })
  return seen
}

const start = async ($: any, w: any) => {
  await $.session.start({ surface: 'terminal', isInteractive: true, cwd: '/work' })
  await w.clock.advance(50)
}
const full = () => ({
  unsorted: [item('B-1', 'Fix the export'), item('B-4', 'Prices in cents', { kind: 'decision', session: 'now' })],
  proposed: [item('B-2', 'A dark theme', { kind: 'idea' })],
  waiting: [item('B-3', 'Which region?', { kind: 'question' })],
})

test('the line above the prompt counts what is in the net, and an empty net has none', async ($, on) => {
  let inbox: any = full()
  const w = world(on, () => inbox)
  await start($, w)
  let ui = await $.ui.mount({ ...BAND, surface: 'terminal' })
  expect(await ui.find({ type: 'Text', text: '4 in the net · 2 wait for you' })).toBeDefined()
  await ui.unmount()

  inbox = { unsorted: [], proposed: [], waiting: [] }
  await $.turn.complete({ turnId: 't', reason: 'answer', answer: '', durationMs: 0, isAborted: false })
  await w.clock.advance(50)
  ui = await $.ui.mount({ ...BAND, surface: 'terminal' })
  expect(await ui.find({ type: 'Text', text: /in the net/ })).toBeUndefined()
})

test('the line above the prompt leads into the chat', async ($, on) => {
  const inbox: any = { unsorted: [], proposed: [], waiting: [] }
  const w = world(on, () => inbox)
  await start($, w)
  inbox.unsorted = [item('B-1', 'Mine', { session: 'now' })]
  await $.tool.call({ tool: 'Bash', command: 'bycatch add x' })
  await w.clock.advance(1000)
  let ui = await $.ui.mount({ ...BAND, surface: 'desktop' })
  expect(await ui.find({ type: 'Text', text: '1 in the net' })).toBeDefined()
  expect(await ui.find({ key: 'go' })).toBeUndefined()
  await ui.unmount()

  inbox.proposed = [item('B-2', 'A dark theme')]
  await $.tool.call({ tool: 'Bash', command: 'bycatch sort B-2 --ask' })
  await w.clock.advance(1000)
  ui = await $.ui.mount({ ...BAND, surface: 'desktop' })
  await ui.press({ key: 'go' })
  expect(w.prompts).toHaveLength(1)
  expect(w.prompts[0].text).toMatch(/^What waits for me in Bycatch\?/)
  expect(new Set(w.runs)).toEqual(new Set(['sort --json']))
})

test('switched off it draws nothing until /net brings it back', async ($, on) => {
  const w = world(on, full())
  await start($, w)
  await $.command.run({ command: 'net', args: 'off' })
  expect(w.saved.get('off')).toBe(true)
  let ui = await $.ui.mount({ ...BAND, surface: 'terminal' })
  expect(await ui.find({ type: 'Text', text: /in the net/ })).toBeUndefined()
  await ui.unmount()
  await $.command.run({ command: 'net', args: '' })
  expect(w.saved.get('off')).toBe(false)
  ui = await $.ui.mount({ ...BAND, surface: 'terminal' })
  expect(await ui.find({ type: 'Text', text: /in the net/ })).toBeDefined()
})

test('an app that joins after the start gets the line above the prompt', async ($, on) => {
  let redraws = 0
  on('ui.invalidate', () => ((redraws += 1), { value: undefined }))
  on('session.attach', (_: any, e: any) => ({ clientId: e.clientId }))
  const w = world(on, full())
  await start($, w)
  const before = redraws
  await $.session.attach({ surface: 'desktop', clientId: 'desktop:default' })
  await w.clock.advance(50)
  expect(redraws).toBeGreaterThan(before)
})

test('/net says the count in plain words', async ($, on) => {
  const w = world(on, full())
  await start($, w)
  expect((await $.command.run({ command: 'net', args: '' })).text).toBe('4 in the net · 2 wait for you.')
})

test('what sleeps is counted', async ($, on) => {
  const w = world(on, { ...full(), asleep: 280 })
  await start($, w)
  expect((await $.command.run({ command: 'net', args: '' })).text).toBe('284 in the net · 2 wait for you · 280 asleep.')
})

test('where nobody set Bycatch up it stays silent, and /net says how to start', async ($, on) => {
  const w = world(on, { error: { code: 'not_found', message: 'no backlog here' } })
  await start($, w)
  const ui = await $.ui.mount({ ...BAND, surface: 'terminal' })
  expect(await ui.find({ type: 'Text' })).toBeUndefined()
  expect((await $.command.run({ command: 'net', args: '' })).text).toMatch(/\/bycatch:setup/)
})

test('without the program it says so in words', async ($, on) => {
  const w = world(on, null)
  await start($, w)
  expect((await $.command.run({ command: 'net', args: '' })).text).toBe('The program bycatch was not found.')
})
