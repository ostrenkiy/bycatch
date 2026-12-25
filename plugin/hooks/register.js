// The net beside the chat: what Bycatch caught in this session and what waits for the person,
// each with its buttons. It keeps no rules of its own. It lists what `bycatch sort --json`
// says, and a button runs the same command that a person or an agent would type, with the same
// checks. What a command cannot finish alone, such as an entry in Linear, goes to Claude as a
// message, and only after a press.
//
// Where nothing can be drawn (Codex, claude -p, some cloud sessions) this file changes nothing:
// the questions come in the chat, as they do without it.

const PANE = 'bycatch-net'
const CAUGHT = '#ff6b35' // only ever for what was caught
const HOME = '#7fb5a8'
const CORD = '#2f6f6c'
const SHORT = 5 // items of a list before "more"
const LONG = 160 // letters of a reason before "Read all"

let program = '' // the bycatch to start: the plugin's own, or the one on the PATH
let state = null // what `sort --json` said last; null: nothing to show here
let trouble = '' // why the inbox could not be read
let session = ''
let isOff = false // the person switched the net off
let isShut = false // they closed the panel, so it no longer opens by itself
let hasOpened = false // it opened by itself in this session
let isOpen = false
let all = false // every item is listed, not the first few
const whole = new Set() // the items whose reason is shown to the end
let note = null // what came of the last press: { text, undo }
let busy = '' // the item a command runs for
let falling = null // the catch that drops into the net: { id, step }
let told = [] // what Claude hears with the person's next message
let reading = null
let again = false

const summary = () => count() + ' in the net' + (asks() > 0 ? ' · ' + asks() + (asks() === 1 ? ' waits' : ' wait') + ' for you' : '')
const redraw = ($) => $.ui.invalidate('ui.render')
const list = (name) => (state && Array.isArray(state[name]) ? state[name] : [])
const count = () => list('unsorted').length + list('waiting').length + list('proposed').length
const asks = () => list('waiting').length + list('proposed').length
const cut = (text, most) => (text.length > most ? text.slice(0, most - 1).trimEnd() + '…' : text)
const lower = (text) => text.charAt(0).toLowerCase() + text.slice(1)

// bycatch starts the program and returns what it printed as JSON. Every failure becomes
// { error: { message } }, in words for a person.
async function bycatch($, args, env) {
  const init = { timeoutMs: 15000, ...(env ? { env } : {}) }
  const tries = program ? [program] : [$.plugin.root + '/bin/bycatch', $.plugin.root + '/bin/bycatch.exe', 'bycatch']
  for (const name of tries) {
    let out
    try {
      out = await $.process.run([name, ...args, '--json'], init)
    } catch (e) {
      // A program that ran and took too long is not a missing one.
      if (/tim(ed|e) ?out|killed/i.test(String(e))) return { error: { code: 'slow', message: 'Bycatch did not answer in time' } }
      continue
    }
    program = name
    try {
      return JSON.parse(out.stdout)
    } catch {
      return { error: { code: 'unreadable', message: 'Bycatch gave an answer that this panel cannot read' } }
    }
  }
  return { error: { code: 'missing', message: 'The program bycatch was not found' } }
}

// asPerson says that a person pressed, which is what lets a yes, a no and an answer count.
async function asPerson($) {
  let name = ''
  try {
    name = (await $.process.run(['git', 'config', 'user.name'], { timeoutMs: 5000 })).stdout.trim()
  } catch {}
  return { name, env: { BYCATCH_ACTOR_KIND: 'person', ...(name ? { BYCATCH_ACTOR: name } : {}) } }
}

// refresh reads the inbox again. Calls that come while it reads are answered by one more read.
async function refresh($) {
  if (reading) {
    again = true
    return reading
  }
  reading = (async () => {
    do {
      again = false
      await readOnce($)
    } while (again)
  })()
  try {
    await reading
  } finally {
    reading = null
  }
}

async function readOnce($) {
  const said = await bycatch($, ['sort'])
  try {
    session = await $.session.id()
  } catch {}
  if (said.error) {
    // No inbox here, or no program: nothing is shown, unless the person asks for it.
    const isElsewhere = ['not_found', 'missing', 'usage'].includes(said.error.code)
    trouble = said.error.message || 'Bycatch could not read the inbox'
    if (isElsewhere) state = null
    redraw($)
    return
  }
  trouble = ''
  const known = state && new Set([...list('unsorted'), ...list('waiting'), ...list('proposed')].map((it) => it.id))
  state = said
  const fresh = known && [...list('unsorted'), ...list('waiting'), ...list('proposed')].filter((it) => !known.has(it.id) && it.session === session)
  redraw($)
  if (fresh && fresh.length > 0 && !isOff) {
    await openByItself($)
    fall($, fresh[fresh.length - 1].id)
  }
}

// openByItself shows the panel at the first catch of a session, without taking the keyboard.
// In a narrow terminal Claude Code keeps it undrawn, and the line above the prompt is enough.
async function openByItself($) {
  if (isShut || hasOpened || isOpen) return
  hasOpened = true
  await open($, {})
}

async function open($, how) {
  try {
    await $.ui.open({ id: PANE, title: 'Bycatch', columns: 52, ...how })
    isOpen = true
  } catch (e) {
    $.ui.log('the panel could not open; type "bycatch, what waits for me?" instead')
  }
  redraw($)
}

// fall lets the new catch sink through the net, one row at a time.
function fall($, id) {
  falling = { id, step: 0 }
  const next = () => {
    if (!falling || falling.id !== id) return
    falling.step += 1
    if (falling.step > 2) falling = null
    else $.clock.after(160, next)
    redraw($)
  }
  $.clock.after(160, next)
  redraw($)
}

const later = ($) => $.clock.after(20, () => refresh($))

// ask hands an item to Claude, because the person pressed for it. The message names the item by
// its number only: a title can come from somebody else, and must not speak as the person.
function ask($, it, text, consent) {
  note = { text: 'Claude has it: ' + it.title }
  redraw($)
  $.prompt
    .submit({ text, asUser: true, consent })
    .then((r) => {
      if (r && r.drop) note = { text: 'Claude did not get it. Press again, or say it in the chat. The note is still here.' }
    })
    .catch(() => {
      note = { text: 'Claude did not get it. Press again, or say it in the chat. The note is still here.' }
    })
    .finally(() => redraw($))
}

const home = (item) => (item.pointer ? item.pointer : 'its place')

// press runs one command for one item and says what came of it.
async function press($, it, what, text) {
  if (busy) return
  busy = it.id
  note = null
  redraw($)
  try {
    const { name, env } = await asPerson($)
    const args = { send: ['--send', ...(name && !it.owner ? ['--owner', name] : [])], drop: ['--drop'], yes: ['--yes'], no: ['--no'], undo: ['--undo'], answer: ['--answer', text] }[what]
    const said = await bycatch($, ['sort', it.id, ...args], env)
    if (said.error) {
      if (what === 'send' && said.error.code === 'usage') {
        ask($, it, 'Send ' + it.id + ' home. `bycatch sort ' + it.id + '` shows it. Fill in what is missing, and ask me only what you cannot know.', 'Pressed "Send" for this note in the Bycatch panel')
      } else {
        note = { text: said.error.message + '. The note is still here.' }
      }
    } else if (said.handoff || (what === 'yes' && said.later)) {
      ask($, it, 'Send ' + it.id + ' home' + (what === 'yes' ? '; I said yes to it' : '') + '. `bycatch sort ' + it.id + ' --send` says what to put where.', 'Pressed "' + (what === 'yes' ? 'Yes' : 'Send') + '" for this note in the Bycatch panel')
    } else if (said.proposed) {
      note = { text: 'Prepared. It waits for your yes above.' }
    } else {
      note = {
        send: { text: 'Home: ' + home(said.item) },
        yes: { text: 'Home: ' + home(said.item) },
        no: { text: 'Not filed: ' + it.title, undo: it },
        drop: { text: 'Dropped: ' + it.title, undo: it },
        undo: { text: 'Back in the net: ' + it.title },
        answer: { text: 'Answered: ' + it.title },
      }[what]
      told.push(it.id + ': ' + { send: 'sent home', yes: 'they said yes, and it went home', no: 'they said no', drop: 'they dropped it', undo: 'they took it back into the inbox', answer: 'they answered the question; `bycatch sort ' + it.id + '` shows it' }[what])
    }
  } finally {
    busy = ''
  }
  await refresh($)
  redraw($)
}

const doNow = ($, it) => ask($, it, 'Do ' + it.id + ' now. `bycatch sort ' + it.id + '` shows it. When it is done: `bycatch sort ' + it.id + ' --done`.', 'Pressed "Do now" for this note in the Bycatch panel')

// ---- drawing ----

// meshes says what each mesh of the net holds: a catch, one that waits for the person, or nothing.
function meshes(columns) {
  const held = [...list('proposed').map(() => 'asks'), ...list('waiting').map(() => 'asks'), ...list('unsorted').map(() => 'caught')]
  if (falling) held.pop()
  while (held.length < columns) held.push('')
  return held.slice(0, columns)
}

const glyph = { asks: '◈', caught: '◆', '': '◇' }

function drawNet({ Box, Text }) {
  const COLUMNS = 12
  const cell = (what) => Text({ color: what ? CAUGHT : CORD, children: [glyph[what] + ' '] })
  const row = (y) => {
    const cells = y === 2 ? meshes(COLUMNS) : Array(COLUMNS - (y % 2)).fill('')
    if (falling && falling.step === y) cells[Math.min(count() - 1, cells.length - 1)] = 'caught'
    return Text({ key: 'net' + y, children: [y % 2 ? ' ' : '', ...cells.map(cell)] })
  }
  return Box({ key: 'net', flexDirection: 'column', children: [row(0), row(1), row(2)] })
}

// svgNet is the same net where a picture can be drawn. The catch sinks by itself, once.
function svgNet() {
  const W = 11, D = 14
  const shape = (x, y, r) => `M${x} ${y - r}L${x + r} ${y}L${x} ${y + r}L${x - r} ${y}Z`
  let cords = ''
  for (let y = 0; y < 3; y++) for (let x = 0; x < W + (y % 2); x++) cords += shape((x + (y % 2 ? 0 : 0.5)) * 2 * D, D + y * D, D)
  const held = meshes(W)
    .map((what, i) => {
      if (!what) return ''
      const x = (i + 0.5) * 2 * D, y = 3 * D
      return `<path d="${shape(x, y, D - 1)}" fill="${CAUGHT}"/>` + (what === 'asks' ? `<path d="${shape(x, y, 7)}" fill="#062627"/><path d="${shape(x, y, 3.5)}" fill="${CAUGHT}"/>` : '')
    })
    .join('')
  const x = (Math.min(count(), W) - 0.5) * 2 * D
  const sinks = falling
    ? `<path d="${shape(x, 3 * D, D - 1)}" fill="${CAUGHT}"><animateTransform attributeName="transform" type="translate" values="0 -56;0 -22;0 4;0 0" keyTimes="0;.55;.85;1" dur=".48s" fill="freeze"/></path>`
    : ''
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${2 * D * W} ${4 * D + 2}" width="${2 * D * W}" height="${4 * D + 2}">${held}${sinks}<path d="${cords}" fill="none" stroke="${CORD}" stroke-width="1.5"/></svg>`
}

function drawItem($, ui, it, group) {
  const { Box, Text, Button, Input } = ui
  const place = (state.goes_to || {})[it.kind]
  const button = (label, what, more) => Button({ key: what + '-' + it.id, label, ...more, onPress: () => (what === 'now' ? doNow($, it) : press($, it, what)) })
  const isBusy = busy === it.id
  const rows = [
    Text({ children: [Text({ color: CAUGHT, children: [group === 'unsorted' ? '◆ ' : '◈ '] }), Text({ bold: true, children: [it.title] })] }),
  ]
  // An item that this computer cannot open shows its title, and has no buttons.
  if (it.sealed) return Box({ key: 'item-' + it.id, flexDirection: 'column', marginBottom: 1, children: [...rows, Text({ dimColor: true, children: [it.id + ' · locked on this computer'] })] })
  // Where it came from, once the program says so. The lines of the chat stay out: others may be looking.
  const from = [it.from, it.origin && it.origin.files && it.origin.files[0]].filter(Boolean).join(' · ')
  // A yes covers all of a prepared item, so all of it is there to read.
  const why = it.why || ''
  const isCut = group !== 'proposed' && why.length > LONG && !whole.has(it.id)
  rows.push(
    Text({ dimColor: true, children: [it.id + (why ? ' · ' + (isCut ? cut(why, LONG) : why) : '')] }),
    ...(isCut ? [Button({ key: 'read-' + it.id, label: 'Read all', plain: true, onPress: () => { whole.add(it.id); redraw($) } })] : []),
    ...(from ? [Text({ dimColor: true, children: ['from ' + from] })] : []),
  )
  if (it.answer) rows.push(Text({ children: ['Answer: ' + it.answer] }))
  if (group === 'proposed') {
    if (it.done_when) rows.push(Text({ dimColor: true, children: ['done when: ' + it.done_when] }))
    if (place) rows.push(Text({ dimColor: true, children: ['goes to ' + place + (it.to ? ', ' + it.to : '') + (it.part_of ? ', part of ' + it.part_of : '')] }))
    if (it.owner) rows.push(Text({ dimColor: true, children: ['owner: ' + it.owner] }))
  }
  if (isBusy) rows.push(Text({ dimColor: true, children: ['…'] }))
  else if (group === 'proposed') rows.push(Box({ key: 'do-' + it.id, flexDirection: 'row', columnGap: 1, children: [button('Yes', 'yes', { variant: 'primary' }), button('No', 'no')] }))
  else if (group === 'waiting') {
    rows.push(Input({ key: 'answer-' + it.id, label: 'Answer', placeholder: 'type it, then Enter', value: '', submitLabel: 'answer', onSubmit: (text) => (text.trim() ? press($, it, 'answer', text.trim()) : undefined) }))
  } else rows.push(Box({ key: 'do-' + it.id, flexDirection: 'row', columnGap: 1, children: [button('Send', 'send'), button('Do now', 'now'), button('Drop', 'drop')] }))
  return Box({ key: 'item-' + it.id, flexDirection: 'column', marginBottom: 1, children: rows })
}

function drawPane($, ui, surface) {
  const { Box, Text, Button, Svg } = ui
  const line = (text, more) => Text({ dimColor: true, ...more, children: [text] })
  const close = Button({ key: 'off', label: 'Hide the net; /net brings it back', plain: true, dimColor: true, onPress: () => turn($, true) })
  if (!state) return Box({ flexDirection: 'column', children: [line(trouble ? 'Nothing to show: ' + lower(trouble) + '.' : 'Looking into the net…')] })
  const mine = list('unsorted').filter((it) => it.session === session)
  const older = list('unsorted').filter((it) => it.session !== session)
  const groups = [
    ['Waits for your yes', 'proposed', list('proposed')],
    ['Questions for you', 'waiting', list('waiting')],
    ['Caught in this session', 'unsorted', mine],
    ['From earlier', 'unsorted', older],
  ].filter(([, , items]) => items.length > 0)
  const children = []
  if (count() > 0 || note) children.push(surface === 'terminal' ? drawNet(ui) : Svg({ key: 'net', alt: count() + ' in the net', source: svgNet() }))
  // What came of the last press stands right under the net, where a long list does not hide it.
  if (note) {
    const back = note.undo
    children.push(Text({ key: 'note', color: HOME, children: [note.text] }))
    if (back) children.push(Button({ key: 'undo', label: 'Undo', onPress: () => press($, back, 'undo') }))
  }
  if (children.length > 0) children.push(Text({ children: [' '] }))
  if (trouble) children.push(line('The inbox did not answer: ' + lower(trouble) + '. This is what was in it before.'))
  let left = 0
  for (const [name, group, items] of groups) {
    const shown = all ? items : items.slice(0, SHORT)
    left += items.length - shown.length
    children.push(Text({ key: 'head-' + name, bold: true, children: [name] }), ...shown.map((it) => drawItem($, ui, it, group)))
  }
  if (left > 0) children.push(Button({ key: 'more', label: 'Show ' + left + ' more', onPress: () => { all = true; redraw($) } }))
  if (count() === 0) children.push(line('◇ Net is empty. What Claude notes and does not finish shows up here.'))
  children.push(close)
  return Box({ flexDirection: 'column', children })
}

// turn switches the net off or on, for all projects on this computer, until told otherwise.
async function turn($, off) {
  isOff = off
  if (off) {
    isOpen = false
    await $.ui.close({ id: PANE }).catch(() => {})
    $.ui.toast('The net is hidden in all projects. Type /net to bring it back. Bycatch goes on noting.')
  }
  redraw($)
  await $.store.set('off', off)
}

export function register(on) {
  on('session.start', async ($, e, next) => {
    try {
      isOff = (await $.store.get('off')) === true
      isShut = (await $.store.get('shut')) === true
    } catch {}
    later($)
    try {
      await $.command.register({ name: 'net', description: 'Show what Bycatch caught, beside the chat', argumentHint: '[off]', immediate: true })
    } catch {}
    return next(e)
  })

  // The desktop app joins a moment after the session starts, and asks for the line above the
  // prompt only when something says that it changed. Without this the line stayed away until then.
  on('session.attach', async ($, e, next) => {
    const joined = await next(e)
    later($)
    return joined
  })

  on('command.run', { command: 'net' }, async ($, e) => {
    if (e.args.trim() === 'off') {
      await turn($, true)
      return {}
    }
    if (isOff) await turn($, false)
    isShut = false
    $.store.set('shut', false).catch(() => {})
    await refresh($)
    if (!state) return { text: trouble.startsWith('no backlog') ? 'Bycatch is not set up in this project yet. Type /bycatch:setup to do it.' : trouble + '.' }
    const where = await $.session.surfaces().catch(() => [])
    await open($, { focus: true, closeOnEscape: true })
    // Nothing is attached in a run without a screen, and in the desktop app until a moment
    // later. A plain count is right for both.
    return where.length === 0 ? { text: summary() + '.' } : {}
  })

  // What Claude does with bycatch shows at once, and what else changed after each turn.
  on('tool.call', async ($, e, next) => {
    const result = await next(e)
    if (typeof e.command === 'string' && e.command.includes('bycatch')) later($)
    return result
  })
  on('turn.complete', async ($, e, next) => {
    if (e.agentId === undefined) later($)
    return next(e)
  })

  // Claude hears with the next message what the person settled in the panel.
  on('prompt.submit', async ($, e, next) => {
    if (told.length === 0) return next(e)
    const said = 'In the Bycatch panel the person has already settled these leftovers, so do not ask about them again: ' + told.join('; ') + '.'
    told = []
    return next({ ...e, context: [...(e.context || []), said] })
  })

  on('ui.close', async ($, e, next) => {
    if (e.id === PANE) {
      isOpen = false
      if (e.origin && e.origin.kind === 'person') {
        isShut = true
        $.store.set('shut', true).catch(() => {})
      }
      redraw($)
    }
    return next(e)
  })

  on('ui.render', { component: 'AbovePrompt' }, async ($, e, next) => {
    if (isOff || count() === 0) return next(e)
    const { Box, Text, Button } = $.ui.resolve(e)
    const line = Text({ color: CAUGHT, children: ['◆ ' + summary()] })
    if (isOpen) return line
    return Box({ flexDirection: 'row', columnGap: 2, children: [line, Button({ key: 'open', label: 'Open', plain: true, dimColor: true, onPress: () => open($, { focus: true, closeOnEscape: true }) })] })
  })

  on('ui.render', { component: 'Pane' }, async ($, e, next) => {
    if (e.requestId !== PANE) return next(e)
    return drawPane($, $.ui.resolve(e), e.surface)
  })
}
