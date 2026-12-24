<script lang="ts">
  import Card from './Card.svelte'
  import Pill from './Pill.svelte'
  import { api, type Notifications } from './api'
  import { ago } from './format'

  // Which channels an app's notifications, and its mail to the owner, go to. The gateway
  // applies the rules (mail_gateway/channels.py, targets and mail_targets); this only edits them.

  let { info, onchange }: { info: Notifications; onchange: (n: Notifications) => void } = $props()

  const DEFAULT = '*'
  const MAIL = '*mail'

  // The row being edited: an app, DEFAULT, MAIL, or '' for a new exception.
  let editing = $state<string | null>(null)
  let app = $state('')
  let picked = $state<string[]>([])
  let everywhere = $state(false)
  let busy = $state(false)
  let error = $state('')

  const rules = $derived(info.rules ?? [])
  const fallback = $derived(rules.find((r) => r.app === DEFAULT))
  const mail = $derived(rules.find((r) => r.app === MAIL))
  const exceptions = $derived(rules.filter((r) => r.app !== DEFAULT && r.app !== MAIL))
  // Also what a new exception covers.
  const what = $derived(info.mailRules ? 'Everything' : 'Notifications')
  const coversMail = $derived(!!info.mailRules && editing !== DEFAULT)
  const suggestions = $derived((info.apps ?? []).filter((a) => !rules.some((r) => r.app === a.name)))
  const cleanApp = $derived(app.toLowerCase().replace(/[^a-z0-9-]/g, '').slice(0, 20))

  const discarded = $derived(
    editing === DEFAULT
      ? 'notifications without their own rule'
      : editing === MAIL
        ? 'emails to you without their own rule'
        : info.mailRules
          ? "this app's notifications and emails to you"
          : "this app's notifications",
  )

  const label = (name: string) => (name === 'email' ? 'Email' : name)
  const isOn = (name: string) => info.channels.some((c) => c.name === name && c.enabled)

  function edit(key: string) {
    editing = key
    error = ''
    app = key === DEFAULT || key === MAIL ? '' : key
    const rule = rules.find((r) => r.app === key)
    everywhere = key === DEFAULT && !rule
    if (key === MAIL && !rule) picked = ['email']
    else picked = rule ? [...rule.channels] : info.channels.filter((c) => c.enabled).map((c) => c.name)
  }

  async function run(call: () => Promise<Notifications>) {
    busy = true
    error = ''
    try {
      onchange(await call())
      editing = null
    } catch (e) {
      error = (e as Error).message
    } finally {
      busy = false
    }
  }

  const path = (key: string) => `/api/notifications/rules/${encodeURIComponent(key)}`

  function save() {
    const key = editing === '' ? cleanApp : editing!
    if (editing === '' && rules.some((r) => r.app === key)) {
      error = `There is already a rule for ${key}.`
      return
    }
    if (key === DEFAULT && everywhere) {
      if (fallback) run(() => api.delete<Notifications>(path(DEFAULT)))
      else editing = null
      return
    }
    run(() => api.post<Notifications>('/api/notifications/rules', { app: key, channels: $state.snapshot(picked) }))
  }

  function toggle(name: string) {
    picked = picked.includes(name) ? picked.filter((p) => p !== name) : [...picked, name]
  }
</script>

{#snippet targets(names: string[], mail = false)}
  {#if !names.length}
    <Pill tone="warn">Nowhere</Pill>
  {:else}
    <span class="targets">
      {#each names as n (n)}
        {#if isOn(n) || (mail && names.length === 1 && n === 'email')}<Pill tone="info">{label(n)}</Pill>{:else}<Pill>{label(n)} (off)</Pill>{/if}
      {/each}
    </span>
    {#if !names.some(isOn) && !(mail && names.join() === 'email')}
      <div class="small warn-text">All of these are off, so this rule is ignored for now.</div>
    {/if}
  {/if}
{/snippet}

{#snippet editor()}
  <form onsubmit={(e) => { e.preventDefault(); save() }}>
    {#if editing === ''}
      <label class="app">
        <span>App</span>
        <input list="known-apps" bind:value={app} oninput={() => (error = "")} spellcheck="false" autocomplete="off" placeholder="backup" />
        <datalist id="known-apps">
          {#each suggestions as s (s.name)}<option value={s.name}>last seen {ago(new Date(s.last * 1000).toISOString())}</option>{/each}
        </datalist>
        <span class="subtle small">
          {#if app && cleanApp !== app}Will be saved as “{cleanApp}”.
          {:else if suggestions.length}Apps that have sent {info.mailRules ? 'something' : 'a notification'} are suggested.
          {:else}The name the app gives when it sends {info.mailRules ? 'an email or a notification' : 'a notification'}.{/if}
        </span>
      </label>
    {/if}
    <fieldset>
      <legend class="sr">Send to</legend>
      {#if editing === DEFAULT}
        <label class="check"><input type="checkbox" bind:checked={everywhere} /> Every channel that is on</label>
      {/if}
      {#if !(editing === DEFAULT && everywhere)}
        {#each info.channels as c (c.name)}
          <label class="check">
            <input type="checkbox" checked={picked.includes(c.name)} onchange={() => toggle(c.name)} />
            {label(c.name)}{#if !c.enabled}{' '}<span class="subtle">(off)</span>{/if}
          </label>
        {/each}
      {/if}
    </fieldset>
    {#if !everywhere && !picked.length}
      <p class="small warn-text">
        Nothing is selected: {discarded} will be discarded{coversMail ? ', including password resets and sign-in codes' : ''}.
      </p>
    {:else if coversMail && picked.some((p) => p !== 'email')}
      <p class="small subtle">
        Password resets and sign-in codes {editing === MAIL ? 'from your apps' : 'from this app'} will also be readable there. Emails
        with files or a long text are always emailed too.
      </p>
    {/if}
    {#if error}<p class="error small" role="alert">{error}</p>{/if}
    <div class="buttons">
      <button class="primary" type="submit" disabled={busy || (editing === '' && !cleanApp)}>{busy ? 'Saving…' : 'Save'}</button>
      <button type="button" onclick={() => (editing = null)} disabled={busy}>Cancel</button>
    </div>
  </form>
{/snippet}

<Card title="Rules">
  {#snippet actions()}
    {#if info.rules && editing !== ''}<button onclick={() => edit('')} disabled={busy}>Add a rule for an app</button>{/if}
  {/snippet}
  {#if !info.rules}
    <p class="subtle">Update this box to choose where each app's notifications go.</p>
  {:else}
    <div class="table-wrap">
      <table>
        <thead><tr><th>Received from</th><th>Goes to</th><th><span class="sr">Actions</span></th></tr></thead>
        <tbody>
          {#each exceptions as r (r.app)}
            <tr>
              <td>{what} from <strong>{r.app}</strong></td>
              {#if editing === r.app}
                <td colspan="2">{@render editor()}</td>
              {:else}
                <td>{@render targets(r.channels)}</td>
                <td class="end">
                  <div class="buttons">
                    <button onclick={() => edit(r.app)} disabled={busy}>Change</button>
                    <button onclick={() => run(() => api.delete<Notifications>(path(r.app)))} disabled={busy}>Remove</button>
                  </div>
                </td>
              {/if}
            </tr>
          {/each}
          {#if editing === ''}
            <tr>
              <td>{what} from an app</td>
              <td colspan="2">{@render editor()}</td>
            </tr>
          {/if}
          <tr>
            <td>
              {#if info.mailRules}{exceptions.length ? 'All other emails to you' : 'Emails to you'}{:else}Emails sent by apps{/if}
              <div class="subtle small mono">smtp:587</div>
            </td>
            {#if editing === MAIL}
              <td colspan="2">{@render editor()}</td>
            {:else}
              <td>
                {@render targets(mail?.channels ?? ['email'], true)}
                {#if !info.mailRules}<div class="subtle small">Always, to whoever each email is addressed to</div>{/if}
              </td>
              <td class="end">
                {#if info.mailRules}
                  <div class="buttons"><button onclick={() => edit(MAIL)} disabled={busy}>Change</button></div>
                {/if}
              </td>
            {/if}
          </tr>
          <tr>
            <td>{exceptions.length ? 'All other notifications' : 'Notifications'} <div class="subtle small mono">notification:8080</div></td>
            {#if editing === DEFAULT}
              <td colspan="2">{@render editor()}</td>
            {:else}
              <td>
                {#if fallback}{@render targets(fallback.channels)}{:else}Every channel that is on{/if}
              </td>
              <td class="end"><div class="buttons"><button onclick={() => edit(DEFAULT)} disabled={busy}>Change</button></div></td>
            {/if}
          </tr>
        </tbody>
      </table>
    </div>
    {#if info.mailRules}
      <p class="subtle small foot">
        “You” is {info.ownerEmail || 'the owner of this box'}. Emails to anyone else, such as invitations, are always
        emailed to them.
      </p>
    {/if}
    {#if error && editing === null}<p class="error">{error}</p>{/if}
  {/if}
</Card>

<style>
  td {
    padding: 0.65rem 0.5rem;
  }
  .foot {
    margin: 0.8rem 0 0;
  }
  .targets,
  .buttons {
    display: flex;
    gap: 0.4rem;
    flex-wrap: wrap;
  }
  .end .buttons {
    justify-content: flex-end;
  }
  .buttons button {
    padding: 0.3rem 0.7rem;
  }
  form {
    display: grid;
    gap: 0.7rem;
    max-width: 24rem;
  }
  form p {
    margin: 0;
  }
  .app {
    display: grid;
    gap: 0.25rem;
  }
  fieldset {
    border: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 0.4rem;
  }
  .check {
    display: flex;
    align-items: center;
    gap: 0.45rem;
  }
  .small {
    font-size: 0.8rem;
  }
  .warn-text {
    color: var(--warn-fg);
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
</style>
