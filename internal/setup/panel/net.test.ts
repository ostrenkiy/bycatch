import { expect, mock, test } from 'claude-code/testing'

// Plays Claude Code and the program, and presses the buttons of the panel. Whether it looks
// right needs a real session; what a press runs, and what it never does, is checked here.

const item = (id: string, title: string, more = {}) => ({ id, title, why: 'because of ' + id, kind: 'task', session: 'old', ...more })

const PANE = {
  plugin: 'bycatch',
  component: 'Pane',
  requestId: 'bycatch-net',
  viewport: { columns: 120, rows: 40 },
  props: { title: 'Bycatch', isFocused: true, bodyColumns: 52, placement: 'dock', scroll: { offset: 0, bodyRows: 30 }, view: {} },
} as const
const BAND = { plugin: 'bycatch', component: 'AbovePrompt', requestId: 'band', viewport: { columns: 120, rows: 40 }, props: {} } as const

// world answers every call of the panel. `inbox` is what `bycatch sort --json` says, `answer`
// what a command for one item says.
function world(on: any, inbox: any, answer: (argv: string[]) => any = () => ({ item: {} })) {
  const seen = { runs: [] as any[], prompts: [] as any[], opened: [] as any[], closed: 0, toasts: [] as string[], saved: new Map<string, unknown>(), surfaces: ['terminal'], context: [] as any[], clock: mock.clock(on) }
  on('session.start', () => ({ cwd: '/work' }))
  on('command.register', () => ({ value: undefined }))
  on('session.id', () => ({ value: 'now' }))
  on('session.surfaces', () => ({ value: seen.surfaces }))
  on('store.get', (_: any, e: any) => ({ value: seen.saved.get(e.key) }))
  on('store.set', (_: any, e: any) => (seen.saved.set(e.key, e.value), { value: undefined }))
  on('ui.open', (_: any, e: any) => (seen.opened.push(e), { value: { isPlaced: true } }))
  on('ui.close', () => ((seen.closed += 1), { value: undefined }))
  on('ui.toast', (_: any, e: any) => (seen.toasts.push(e.text), { value: undefined }))
  on('ui.log', () => ({ value: undefined }))
  on('tool.call', () => ({ result: 'ok' }))
  on('turn.complete', () => ({ text: '' }))
  on('prompt.submit', (_: any, e: any) => (seen.prompts.push(e), { text: e.text }))
  on('process.run', (_: any, e: any) => {
    const out = (o: any) => ({ value: { exitCode: o.error ? 1 : 0, stdout: typeof o === 'string' ? o : JSON.stringify(o), stderr: '' } })
    if (e.argv[0] === 'git') return out('Ana Lopez\n')
    if (inbox === null) return { deny: 'spawn ENOENT' }
    const args = e.argv.slice(1)
    if (args.length === 2) return out(typeof inbox === 'function' ? inbox() : inbox)
    seen.runs.push({ args, env: e.init.env })
    return out(answer(args))
  })
  return seen
}

const start = async ($: any, w: any) => {
  await $.session.start({ surface: 'terminal', isInteractive: true, cwd: '/work' })
  await w.clock.advance(50)
}
// open shows a note's buttons, if another note is open now.
const open = async (ui: any, id: string) => {
  if (await ui.find({ key: 'pick-' + id })) await ui.press({ key: 'pick-' + id })
}
const full = () => ({
  unsorted: [item('B-1', 'Fix the export'), item('B-4', 'Prices in cents', { kind: 'decision', session: 'now' })],
  proposed: [item('B-2', 'A dark theme', { kind: 'idea' })],
  waiting: [item('B-3', 'Which region?', { kind: 'question' })],
  goes_to: { idea: 'docs/ideas/' },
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

test('every surface draws the groups, and only a press runs a command', async ($, on) => {
  const w = world(on, full())
  await start($, w)
  for (const surface of ['terminal', 'desktop', 'vscode'] as const) {
    const ui = await $.ui.mount({ ...PANE, surface })
    for (const text of ['Waits for you', 'Caught', 'A dark theme', 'goes to docs/ideas/']) {
      expect(await ui.find({ type: 'Text', text })).toBeDefined()
    }
    await ui.unmount()
  }
  expect(w.runs).toEqual([])
  expect(w.prompts).toEqual([])
})

test('a button runs the command of the same name, as the person', async ($, on) => {
  const w = world(on, full(), (args) => ({ item: { pointer: 'docs/x.md' }, args }))
  await start($, w)
  const ui = await $.ui.mount({ ...PANE, surface: 'terminal' })
  await open(ui, 'B-2')
  await ui.press({ key: 'yes-B-2' })
  expect(await ui.find({ type: 'Text', text: 'Home: docs/x.md' })).toBeDefined()
  await open(ui, 'B-2')
  await ui.press({ key: 'no-B-2' })
  await open(ui, 'B-4')
  await ui.press({ key: 'send-B-4' })
  await open(ui, 'B-1')
  await ui.press({ key: 'drop-B-1' })
  await ui.press({ key: 'undo' })
  await open(ui, 'B-3')
  await ui.input({ key: 'answer-B-3', text: ' Frankfurt ' })
  expect(w.runs.map((r: any) => r.args.join(' '))).toEqual([
    'sort B-2 --yes --json',
    'sort B-2 --no --json',
    'sort B-4 --send --owner Ana Lopez --json',
    'sort B-1 --drop --json',
    'sort B-1 --undo --json',
    'sort B-3 --answer Frankfurt --json',
  ])
  for (const r of w.runs) expect(r.env).toEqual({ BYCATCH_ACTOR_KIND: 'person', BYCATCH_ACTOR: 'Ana Lopez' })
  expect(w.prompts).toEqual([])

  // Claude hears about it once, with the person's next message.
  await $.prompt.submit({ text: 'go on' })
  await $.prompt.submit({ text: 'and on' })
  expect(w.prompts[0].context[0]).toMatch(/B-1: they dropped it; B-1: they took it back/)
  expect(w.prompts[1].context || []).toEqual([])
})

test('what the program cannot do alone goes to Claude, by number and never by title', async ($, on) => {
  const w = world(on, full(), (args) => (args[1] === 'B-1' ? { error: { code: 'usage', message: '--done-when is missing' } } : { handoff: { steps: [] }, item: {} }))
  await start($, w)
  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  await open(ui, 'B-1')
  await ui.press({ key: 'send-B-1' })
  await open(ui, 'B-2')
  await ui.press({ key: 'yes-B-2' })
  await open(ui, 'B-4')
  await ui.press({ key: 'now-B-4' })
  expect(w.prompts.map((p: any) => p.text.split('.')[0])).toEqual(['Send B-1 home', 'Send B-2 home; I said yes to it', 'Do B-4 now'])
  for (const p of w.prompts) expect(p.text).not.toMatch(/export|theme|cents/)
})

test('a command that fails says so, and the note is still there', async ($, on) => {
  const w = world(on, full(), () => ({ error: { code: 'conflict', message: 'Somebody sorted B-1 already' } }))
  await start($, w)
  const ui = await $.ui.mount({ ...PANE, surface: 'terminal' })
  await open(ui, 'B-1')
  await ui.press({ key: 'drop-B-1' })
  expect(await ui.find({ type: 'Text', text: 'Somebody sorted B-1 already. The note is still here.' })).toBeDefined()
  expect(await ui.find({ key: 'drop-B-1' })).toBeDefined()
  expect(await ui.find({ key: 'undo' })).toBeUndefined()
})

test('it never opens by itself, and the line above the prompt leads into the chat', async ($, on) => {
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
  expect(w.opened).toHaveLength(0)
  expect(w.runs).toEqual([])
})

test('the picture stands still in the code while nothing changes, and moves when something leaves', async ($, on) => {
  let inbox: any = full()
  const w = world(on, () => inbox)
  await start($, w)
  const ui = await $.ui.mount({ ...PANE, surface: 'desktop' })
  const source = async () => (await ui.find({ type: 'Svg' })).props.source
  const first = await source()
  expect(first).toMatch(/4 in the net.*2 wait for you/)
  expect(first).toMatch(/repeatCount="indefinite"/)
  expect(first.length).toBeLessThan(131072)
  await $.turn.complete({ turnId: 't', reason: 'answer', answer: '', durationMs: 0, isAborted: false })
  await w.clock.advance(50)
  expect(await source()).toBe(first)
  inbox = { ...full(), proposed: [] }
  await $.turn.complete({ turnId: 'u', reason: 'answer', answer: '', durationMs: 0, isAborted: false })
  await w.clock.advance(50)
  expect(await source()).toMatch(/3 in the net.*fill="freeze"|fill="freeze".*3 in the net/)
  await w.clock.advance(3000)
  expect(await source()).toMatch(/repeatCount="indefinite"/)
})

test('a full net stays within the size of a picture, and lists eight before more', async ($, on) => {
  const many = Array.from({ length: 60 }, (_, i) => item('B-' + (i + 1), 'Note ' + (i + 1)))
  const w = world(on, { unsorted: many, proposed: [], waiting: [] })
  await start($, w)
  const ui = await $.ui.mount({ ...PANE, props: { ...PANE.props, bodyColumns: 110 }, surface: 'desktop' })
  expect((await ui.find({ type: 'Svg' })).props.source.length).toBeLessThan(131072)
  expect(await ui.find({ key: 'pick-B-8' })).toBeDefined()
  expect(await ui.find({ key: 'pick-B-9' })).toBeUndefined()
  await ui.press({ key: 'more' })
  expect(await ui.find({ key: 'pick-B-60' })).toBeDefined()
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
  expect(w.opened).toHaveLength(1)
})

test('an item says where it came from, and a locked one only its title', async ($, on) => {
  const w = world(on, {
    unsorted: [item('B-1', 'Fix the export', { from: 'fix/login, 25 Dec', origin: { files: ['a/form.go:42', 'b.go'], lines: 'secret talk' } }), { id: 'B-2', title: 'Locked one', sealed: true }],
    proposed: [],
    waiting: [],
  })
  await start($, w)
  const ui = await $.ui.mount({ ...PANE, surface: 'terminal' })
  expect(await ui.find({ type: 'Text', text: 'from fix/login, 25 Dec · a/form.go:42' })).toBeDefined()
  expect(JSON.stringify(await ui.drawn())).not.toMatch(/secret talk/)
  expect(await ui.find({ type: 'Text', text: 'Locked one' })).toBeDefined()
  expect(await ui.find({ key: 'drop-B-1' })).toBeDefined()
  expect(await ui.find({ key: 'drop-B-2' })).toBeUndefined()
})

test('all of an item can be read before a press', async ($, on) => {
  const long = 'word '.repeat(60) + 'and the end'
  const w = world(on, {
    unsorted: [item('B-1', 'Long one', { why: long })],
    proposed: [item('B-2', 'Prepared', { why: long, done_when: 'the test passes', part_of: '#12', owner: 'Ana Lopez' })],
    waiting: [],
    goes_to: { task: 'GitHub' },
  })
  await start($, w)
  const ui = await $.ui.mount({ ...PANE, surface: 'terminal' })
  expect(await ui.find({ type: 'Text', text: long })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'done when: the test passes' })).toBeDefined()
  expect(await ui.find({ type: 'Text', text: 'goes to GitHub, part of #12' })).toBeDefined()
  await open(ui, 'B-1')
  expect(await ui.find({ type: 'Text', text: long })).toBeUndefined()
  await ui.press({ key: 'read-B-1' })
  expect(await ui.find({ type: 'Text', text: long })).toBeDefined()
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

test('without a screen /net says the count in plain words', async ($, on) => {
  const w = world(on, full())
  w.surfaces = []
  await start($, w)
  expect((await $.command.run({ command: 'net', args: '' })).text).toBe('4 in the net · 2 wait for you.')
})

test('what sleeps is counted and not drawn', async ($, on) => {
  const w = world(on, { ...full(), asleep: 280 })
  w.surfaces = []
  await start($, w)
  expect((await $.command.run({ command: 'net', args: '' })).text).toBe('284 in the net · 2 wait for you · 280 asleep.')
})

test('where nobody set Bycatch up it stays silent, and /net says how to start', async ($, on) => {
  const w = world(on, { error: { code: 'not_found', message: 'no backlog here' } })
  await start($, w)
  const ui = await $.ui.mount({ ...BAND, surface: 'terminal' })
  expect(await ui.find({ type: 'Text' })).toBeUndefined()
  expect((await $.command.run({ command: 'net', args: '' })).text).toMatch(/\/bycatch:setup/)
  expect(w.opened).toHaveLength(0)
})

test('without the program it says so in words', async ($, on) => {
  const w = world(on, null)
  await start($, w)
  expect((await $.command.run({ command: 'net', args: '' })).text).toBe('The program bycatch was not found.')
})
