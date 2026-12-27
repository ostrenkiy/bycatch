// The line above the prompt. It counts what Bycatch holds and leads into the chat, where the agent goes
// through it with the person. `/net off` hides it on this computer, and `/net` brings it back.
//
// Where nothing can be drawn (Codex, claude -p, some cloud sessions) this file changes nothing:
// the questions come in the chat, as they do without it.

const CAUGHT = '#ff6b35' // only ever for what was caught

let program = '' // the bycatch to start: the plugin's own, or the one on the PATH
let state = null // what `sort --json` said last; null: nothing to show here
let trouble = '' // why the inbox could not be read
let isOff = false // the person switched the line off
let reading = null
let again = false

const asleep = () => (state && state.asleep) || 0
const waits = () => (asks() > 0 ? asks() + (asks() === 1 ? ' waits' : ' wait') + ' for you' : '')
const summary = () => [count() + asleep() + ' in the net', waits(), asleep() > 0 ? asleep() + ' asleep' : ''].filter(Boolean).join(' · ')
const redraw = ($) => $.ui.invalidate('ui.render')
const list = (name) => (state && Array.isArray(state[name]) ? state[name] : [])
const count = () => list('unsorted').length + list('waiting').length + list('proposed').length
const asks = () => list('waiting').length + list('proposed').length

// bycatch starts the program and returns what it printed as JSON. Every failure becomes
// { error: { message } }, in words for a person.
async function bycatch($, args) {
  const tries = program ? [program] : [$.plugin.root + '/bin/bycatch', $.plugin.root + '/bin/bycatch.exe', 'bycatch']
  for (const name of tries) {
    let out
    try {
      out = await $.process.run([name, ...args, '--json'], { timeoutMs: 15000 })
    } catch (e) {
      // A program that ran and took too long is not a missing one.
      if (/tim(ed|e) ?out|killed/i.test(String(e))) return { error: { code: 'slow', message: 'Bycatch did not answer in time' } }
      continue
    }
    program = name
    try {
      return JSON.parse(out.stdout)
    } catch {
      return { error: { code: 'unreadable', message: 'Bycatch gave an answer that cannot be read' } }
    }
  }
  return { error: { code: 'missing', message: 'The program bycatch was not found' } }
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
  if (said.error) {
    // No inbox here, or no program: nothing is shown, unless the person asks for it.
    trouble = said.error.message || 'Bycatch could not read the inbox'
    if (['not_found', 'missing', 'usage'].includes(said.error.code)) state = null
  } else {
    trouble = ''
    state = said
  }
  redraw($)
}

const later = ($) => $.clock.after(20, () => refresh($))

// goThrough leads into the chat, where the agent brings up what waits, a few at a time.
function goThrough($) {
  $.prompt
    .submit({ text: 'What waits for me in Bycatch? Go through it with me here in the chat.', asUser: true, consent: 'Pressed "Go through them" above the prompt' })
    .then((r) => {
      if (r && r.drop) $.ui.toast('Claude did not get it. Ask in the chat: what waits for me?')
    })
    .catch(() => $.ui.toast('Claude did not get it. Ask in the chat: what waits for me?'))
}

// turn switches the line off or on, for all projects on this computer, until told otherwise.
async function turn($, off) {
  isOff = off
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
      await $.command.register({ name: 'net', description: 'Say what is in the net, and show the line above the prompt', argumentHint: '[off]', immediate: true })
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
      return { text: 'The line is hidden in all projects. Type /net to bring it back. Bycatch goes on noting.' }
    }
    if (isOff) await turn($, false)
    await refresh($)
    if (!state) return { text: trouble.startsWith('no backlog') ? 'Bycatch is not set up in this project yet. Type /bycatch:setup to do it.' : trouble + '.' }
    return { text: summary() + '.' }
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

  on('ui.render', { component: 'AbovePrompt' }, async ($, e, next) => {
    if (isOff || count() === 0) return next(e)
    const { Box, Text, Button } = $.ui.resolve(e)
    const line = Text({ children: [Text({ color: CAUGHT, children: ['◆ '] }), Text({ dimColor: asks() === 0, children: [summary()] })] })
    if (asks() === 0) return line
    return Box({ flexDirection: 'row', columnGap: 2, children: [line, Button({ key: 'go', label: 'Go through them', plain: true, dimColor: true, onPress: () => goThrough($) })] })
  })
}
