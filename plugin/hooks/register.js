// The net beside the chat. A line above the prompt counts what Bycatch holds and leads into the
// chat, where the agent goes through it with the person. /net opens a panel for who would rather
// look and press; it never opens by itself. Neither keeps rules of its own. The panel lists what
// `bycatch sort --json` says, and a button runs the same command that a person or an agent would type, with the same
// checks. What a command cannot finish alone, such as an entry in Linear, goes to Claude as a
// message, and only after a press.
//
// Where nothing can be drawn (Codex, claude -p, some cloud sessions) this file changes nothing:
// the questions come in the chat, as they do without it.

import { LivingNet, isMany, pieceMs } from './living-net.js'

const PANE = 'bycatch-net'
const CAUGHT = '#ff6b35' // only ever for what was caught
const HOME = '#7fb5a8'
const CORD = '#2f6f6c'
const SHORT = 8 // notes listed before "more"
const LONG = 160 // letters of a reason before "Read all"

let program = '' // the bycatch to start: the plugin's own, or the one on the PATH
let state = null // what `sort --json` said last; null: nothing to show here
let trouble = '' // why the inbox could not be read
let session = ''
let isOff = false // the person switched the net off
let isOpen = false
let chosen = '' // the note whose reason and buttons are shown
let net = null // the moving net of the picture
let picture = { of: '', source: '' }
let all = false // every item is listed, not the first few
const whole = new Set() // the items whose reason is shown to the end
let note = null // what came of the last press: { text, undo }
let busy = '' // the item a command runs for
let falling = null // the catch that drops into the net: { id, step }
let told = [] // what Claude hears with the person's next message
let reading = null
let again = false

const asleep = () => (state && state.asleep) || 0
const caught = () => count() + asleep() + ' in the net'
const waits = () => (asks() > 0 ? asks() + (asks() === 1 ? ' waits' : ' wait') + ' for you' : '')
const summary = () => [caught(), waits(), asleep() > 0 ? asleep() + ' asleep' : ''].filter(Boolean).join(' · ')
const redraw = ($) => $.ui.invalidate('ui.render')
const list = (name) => (state && Array.isArray(state[name]) ? state[name] : [])
const count = () => list('unsorted').length + list('waiting').length + list('proposed').length
const asks = () => list('waiting').length + list('proposed').length
const isAsked = (it) => list('proposed').includes(it) || list('waiting').includes(it)
const inOrder = () => [...list('proposed'), ...list('waiting'), ...list('unsorted').filter((it) => it.session === session), ...list('unsorted').filter((it) => it.session !== session)]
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
  const before = inOrder().map((it) => it.id)
  const isFirst = !state
  state = said
  const now = inOrder()
  // The next note takes the place of the open one that was settled.
  if (!now.some((it) => it.id === chosen)) chosen = (now[Math.min(Math.max(0, before.indexOf(chosen)), now.length - 1)] || { id: '' }).id
  const fresh = isFirst ? [] : now.filter((it) => !before.includes(it.id) && it.session === session)
  redraw($)
  if (fresh.length > 0 && isOpen) fall($, fresh[fresh.length - 1].id)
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

// fall lets the new catch sink through the net of the terminal, one row at a time.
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
      if (what === 'undo') chosen = it.id
      told.push(it.id + ': ' + { send: 'sent home', yes: 'they said yes, and it went home', no: 'they said no', drop: 'they dropped it', undo: 'they took it back into the inbox', answer: 'they answered the question; `bycatch sort ' + it.id + '` shows it' }[what])
    }
  } finally {
    busy = ''
  }
  await refresh($)
  redraw($)
}

// goThrough leads into the chat, where the agent brings up what waits, a few at a time.
function goThrough($) {
  $.prompt
    .submit({ text: 'What waits for me in Bycatch? Go through it with me here in the chat.', asUser: true, consent: 'Pressed "Go through them" above the prompt' })
    .then((r) => {
      if (r && r.drop) $.ui.toast('Claude did not get it. Ask in the chat: what waits for me?')
    })
    .catch(() => $.ui.toast('Claude did not get it. Ask in the chat: what waits for me?'))
}

const doNow = ($, it) => ask($, it, 'Do ' + it.id + ' now. `bycatch sort --show ' + it.id + '` shows it. When it is done: `bycatch sort --done ' + it.id + '`.', 'Pressed "Do now" for this note in the Bycatch panel')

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

// sceneOf is the net as a picture that moves, for the surfaces that draw one. The same notes give the
// same picture, so a redraw does not start it again. After a change it shows for a moment what
// left or fell in, and then goes on moving.
function sceneOf($, columns) {
  const width = Math.max(320, Math.min(900, Math.round(((columns || 52) * 8) / 20) * 20))
  const notes = inOrder().map((it) => ({ id: it.id, asks: isAsked(it), isOpen: it.id === chosen }))
  const words = count() > 0 ? [caught(), waits() || 'Nothing waits for you'] : ['Net is empty.', 'What Claude does not finish shows up here']
  const of = JSON.stringify([width, notes, words])
  if (picture.of === of) return picture.source
  const isFirst = !net || !net.fits(width, isMany(notes.length))
  if (isFirst) net = new LivingNet(width, isMany(notes.length))
  const moves = net.hold(notes, isFirst)
  picture = { of, source: net.draw(words, !moves) }
  if (moves) {
    $.clock.after(pieceMs, () => {
      if (picture.of !== of) return
      net.goOn()
      picture = { of, source: net.draw(words, true) }
      redraw($)
    })
  }
  return picture.source
}

// drawRow is a note on one line; a press opens it.
function drawRow($, { Box, Text, Button }, it) {
  const mark = Text({ color: CAUGHT, children: [isAsked(it) ? '◈ ' : '◆ '] })
  return Button({
    key: 'pick-' + it.id,
    label: it.title,
    plain: true,
    onPress: () => {
      chosen = it.id
      redraw($)
    },
    children: [
      Box({
        flexDirection: 'row',
        width: '100%',
        children: [mark, Box({ flexGrow: 1, flexShrink: 1, children: [Text({ wrap: 'truncate-end', children: [it.title] })] }), Text({ dimColor: true, children: [' ' + (it.kind || '')] })],
      }),
    ],
  })
}

// drawOpen is the one note that is open: its reason, and its buttons.
function drawOpen($, { Box, Text, Button, Input }, it) {
  const quiet = (text) => Text({ dimColor: true, children: [text] })
  const button = (label, what, more) => Button({ key: what + '-' + it.id, label, ...more, onPress: () => (what === 'now' ? doNow($, it) : press($, it, what)) })
  const buttons = (...all) => Box({ key: 'do-' + it.id, flexDirection: 'row', flexWrap: 'wrap', columnGap: 1, marginTop: 1, children: all })
  const isPrepared = list('proposed').includes(it)
  const rows = []
  if (it.sealed) {
    // This computer cannot open it: it has its title, and no buttons.
    rows.push(quiet(it.id + ' · locked on this computer'))
  } else {
    // A yes covers all of a prepared note, so all of it is there to read.
    const why = it.why || ''
    const isCut = !isPrepared && why.length > LONG && !whole.has(it.id)
    if (why) rows.push(quiet(isCut ? cut(why, LONG) : why))
    if (isCut) rows.push(Button({ key: 'read-' + it.id, label: 'Read all', plain: true, onPress: () => { whole.add(it.id); redraw($) } }))
    if (it.answer) rows.push(Text({ children: ['Answer: ' + it.answer] }))
    const place = (state.goes_to || {})[it.kind]
    if (isPrepared && it.done_when) rows.push(quiet('done when: ' + it.done_when))
    if (isPrepared && place) rows.push(quiet('goes to ' + place + (it.to ? ', ' + it.to : '') + (it.part_of ? ', part of ' + it.part_of : '')))
    if (isPrepared && it.owner) rows.push(quiet('owner: ' + it.owner))
    // Where it came from, once the program says so. The lines of the chat stay out: others may be looking.
    const from = [it.from, it.origin && it.origin.files && it.origin.files[0]].filter(Boolean).join(' · ')
    rows.push(quiet([it.id, from && 'from ' + from].filter(Boolean).join(' · ')))
    if (busy === it.id) rows.push(quiet('…'))
    else if (isPrepared) rows.push(buttons(button('Yes', 'yes', { variant: 'primary' }), button('No', 'no')))
    else if (isAsked(it)) rows.push(Input({ key: 'answer-' + it.id, label: 'Your answer', placeholder: 'type it, then Enter', value: '', submitLabel: 'answer', onSubmit: (text) => (text.trim() ? press($, it, 'answer', text.trim()) : undefined) }))
    else rows.push(buttons(button('Send home', 'send', { variant: 'primary' }), button('Do now', 'now'), button('Drop', 'drop')))
  }
  return Box({
    key: 'item-' + it.id,
    flexDirection: 'column',
    marginY: 1,
    children: [
      Text({ children: [Text({ color: CAUGHT, children: [isAsked(it) ? '◈ ' : '◆ '] }), Text({ bold: true, size: 'heading', children: [it.title] })] }),
      Box({ flexDirection: 'column', paddingLeft: 2, children: rows }),
    ],
  })
}

function drawPane($, ui, e) {
  const { Box, Text, Button, Svg } = ui
  const line = (text, more) => Text({ dimColor: true, ...more, children: [text] })
  if (!state) return Box({ flexDirection: 'column', children: [line(trouble ? 'Nothing to show: ' + lower(trouble) + '.' : 'Looking into the net…')] })
  const children = []
  if (e.surface !== 'terminal') children.push(Svg({ key: 'net', alt: count() > 0 ? summary() : 'Net is empty', isInteractive: true, source: sceneOf($, e.props && e.props.bodyColumns) }))
  else if (count() > 0) children.push(drawNet(ui), Text({ bold: true, children: [summary()] }))
  else children.push(line('◇ Net is empty. What Claude notes and does not finish shows up here.'))
  // What came of the last press stands right under the net, where a long list does not hide it.
  if (note) {
    const back = note.undo
    const said = Text({ key: 'note', color: HOME, children: [note.text] })
    children.push(Box({ key: 'said', flexDirection: 'row', flexWrap: 'wrap', columnGap: 2, marginTop: 1, children: back ? [said, Button({ key: 'undo', label: 'Undo', plain: true, onPress: () => press($, back, 'undo') })] : [said] }))
  }
  if (trouble) children.push(line('The inbox did not answer: ' + lower(trouble) + '. This is what was in it before.'))
  const notes = inOrder()
  const shown = all ? notes : notes.slice(0, SHORT)
  // An open note further down stays in sight.
  const open = notes.find((it) => it.id === chosen)
  if (open && !shown.includes(open)) shown.push(open)
  for (const [name, group] of [['Waits for you', shown.filter(isAsked)], ['Caught', shown.filter((it) => !isAsked(it))]]) {
    if (group.length === 0) continue
    children.push(Text({ key: 'head-' + name, dimColor: true, bold: true, children: [name] }), ...group.map((it) => (it.id === chosen ? drawOpen($, ui, it) : drawRow($, ui, it))))
  }
  if (notes.length > shown.length) children.push(Button({ key: 'more', label: 'Show ' + (notes.length - shown.length) + ' more', plain: true, dimColor: true, onPress: () => { all = true; redraw($) } }))
  children.push(Box({ key: 'foot', marginTop: 1, children: [Button({ key: 'off', label: 'Hide the net; /net brings it back', plain: true, dimColor: true, onPress: () => turn($, true) })] }))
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
      redraw($)
    }
    return next(e)
  })

  on('ui.render', { component: 'AbovePrompt' }, async ($, e, next) => {
    if (isOff || count() === 0) return next(e)
    const { Box, Text, Button } = $.ui.resolve(e)
    const line = Text({ children: [Text({ color: CAUGHT, children: ['◆ '] }), Text({ dimColor: asks() === 0, children: [summary()] })] })
    if (asks() === 0) return line
    return Box({ flexDirection: 'row', columnGap: 2, children: [line, Button({ key: 'go', label: 'Go through them', plain: true, dimColor: true, onPress: () => goThrough($) })] })
  })

  on('ui.render', { component: 'Pane' }, async ($, e, next) => {
    if (e.requestId !== PANE) return next(e)
    return drawPane($, $.ui.resolve(e), e)
  })
}
