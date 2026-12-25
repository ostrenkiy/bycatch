# The Codex app offers the setup after the install

2026-12-25 · Owner: ostrenkiy

ostrenkiy asked for a setup that follows best practice. Chosen by Claude while building it, not yet confirmed:

- **The plugin names its setup skill as `onboardingSkill`.** [OpenAI's page on plugins](https://developers.openai.com/plugins/build/plugins#add-an-onboarding-skill)
  says that the app runs it when a person starts the setup after the install. Until now a person had to begin a session and wait for the hook, which runs only once it is trusted.
- **The marketplace entry has a `policy`,** which the same page asks for. `ON_USE`, because the plugin has nothing to sign in to.
- **It is done before the plugin is released.** Each change of the plugin's files makes Codex ask for the trust again, and so far nobody has it.

Codex 0.180.0 on Linux takes the plugin with both, and lists its four hooks. The step in the app itself was not seen.
