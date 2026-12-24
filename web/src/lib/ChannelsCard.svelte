<script lang="ts">
  import Card from './Card.svelte'
  import Pill from './Pill.svelte'
  import ChannelForm from './ChannelForm.svelte'
  import RulesCard from './RulesCard.svelte'
  import { api, type Notifications, type NotificationChannel } from './api'
  import { ago } from './format'

  let info = $state<Notifications | null>(null)
  let error = $state('')
  // The outcome of the last action on a channel, shown on its row.
  let result = $state<{ name: string; ok: boolean; message: string } | null>(null)
  let busy = $state('')
  let removing = $state('')
  let form = $state<{ replace?: string } | null>(null)

  async function load() {
    if (busy) return
    try {
      const r = await api.get<Notifications>('/api/notifications')
      if (!busy) info = r
      error = ''
    } catch (e) {
      error = (e as Error).message
    }
  }

  $effect(() => {
    load()
    const t = setInterval(load, 30_000)
    return () => clearInterval(t)
  })

  async function act(name: string, call: () => Promise<Notifications>, done = '') {
    busy = name
    removing = ''
    result = null
    let failed = false
    try {
      info = await call()
      if (done) result = { name, ok: true, message: done }
    } catch (e) {
      failed = true
      result = { name, ok: false, message: (e as Error).message }
    } finally {
      busy = ''
    }
    if (failed) load() // the failure is recorded on the channel
  }

  const path = (name: string) => `/api/notifications/channels/${encodeURIComponent(name)}`
  const test = (name: string) =>
    act(name, () => api.post<Notifications>(`${path(name)}/test`), 'Test sent. Check that it arrived.')
  const toggle = (c: NotificationChannel) =>
    act(c.name, () => api.post<Notifications>('/api/notifications/channels', { name: c.name, enabled: !c.enabled }))
  const remove = (name: string) => act(name, () => api.delete<Notifications>(path(name)))

  function saved(n: Notifications, name: string) {
    info = n
    form = null
    test(name)
  }

  const iso = (seconds: number) => new Date(seconds * 1000).toISOString()
  const allOff = $derived(!!info?.supported && info.channels.every((c) => !c.enabled))
</script>

<Card title="Where you get notifications">
  {#snippet actions()}
    {#if info?.supported && !form}<button class="primary" onclick={() => (form = {})}>Add a channel</button>{/if}
  {/snippet}
  {#if !info}
    {#if error}<p class="error">{error}</p>{:else}<p class="subtle">Loading…</p>{/if}
  {:else if !info.supported}
    <p class="subtle">{info.message}</p>
  {:else}
    <p class="subtle intro">Messages from your server and apps, such as a failed backup, go to the channels that are on.</p>
    {#if allOff}
      <p class="warn-text">Every channel is off, so notifications are lost. Turn at least one on.</p>
    {/if}
    <ul>
      {#each info.channels as c (c.name)}
        <li>
          <div class="who">
            <div>
              <strong>{c.builtin ? 'Email' : c.name}</strong>
              {#if !c.enabled}<Pill>Off</Pill>
              {:else if c.lastError}<Pill tone="bad">Not working</Pill>
              {:else if c.lastOk}<Pill tone="ok">Working</Pill>
              {:else}<Pill>Not used yet</Pill>{/if}
            </div>
            <div class="subtle small">
              {#if c.builtin}{info.ownerEmail || 'No address is set on this box'}{:else}{c.service}{/if}
              {#each c.tags as t (t)}<span class="tag">{t}</span>{/each}
              {#if c.lastOk}<span>· last delivered {ago(iso(c.lastOk))}</span>{/if}
            </div>
            {#if c.lastError && result?.name !== c.name}
              <div class="error small">{c.lastError}{c.lastErrorAt ? ` (${ago(iso(c.lastErrorAt))})` : ""}</div>
            {/if}
            {#if result?.name === c.name}
              <div class="small {result.ok ? 'ok-text' : 'error'}" role="status">{result.message}</div>
            {/if}
          </div>
          <div class="buttons">
            {#if removing === c.name}
              <span class="small">Remove {c.name}?</span>
              <button class="danger" onclick={() => remove(c.name)}>Remove</button>
              <button onclick={() => (removing = '')}>Keep</button>
            {:else}
              <button onclick={() => test(c.name)} disabled={busy !== ''}>{busy === c.name ? 'Working…' : 'Test'}</button>
              <button onclick={() => toggle(c)} disabled={busy !== ''}>{c.enabled ? 'Turn off' : 'Turn on'}</button>
              {#if !c.builtin}
                <button onclick={() => (form = { replace: c.name })} disabled={busy !== ''}>Reconnect</button>
                <button onclick={() => (removing = c.name)} disabled={busy !== ''}>Remove</button>
              {/if}
            {/if}
          </div>
        </li>
      {/each}
    </ul>
    {#if form}
      {#key form}
        <ChannelForm channels={info.channels} replace={form.replace} onsaved={saved} oncancel={() => (form = null)} />
      {/key}
    {/if}
    <p class="subtle small foot">
      If a channel keeps failing, the notification is sent to your email instead. Emails your apps send, such as password
      resets, stay emails{info.mailRules ? ' unless a rule below sends them elsewhere' : ''}.
    </p>
    <details>
      <summary class="small">Connect an app</summary>
      <p class="small">Apps on this box that support Apprise or webhooks can notify you at:</p>
      <p><code>{info.endpoint}</code></p>
      <pre>{`curl ${info.endpoint} -H 'Content-Type: application/json' \\
  -d '{"app": "backup", "title": "Backup failed", "body": "Disk full", "type": "failure"}'`}</pre>
    </details>
    {#if error}<p class="error">{error}</p>{/if}
  {/if}
</Card>
{#if info?.supported}
  <div class="rules"><RulesCard {info} onchange={(n) => (info = n)} /></div>
{/if}

<style>
  .rules {
    margin-top: 1rem;
  }
  .intro {
    margin: 0 0 0.5rem;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  li {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 0.75rem 1rem;
    flex-wrap: wrap;
    padding: 0.75rem 0;
    border-bottom: 1px solid var(--border);
  }
  .who {
    display: grid;
    gap: 0.25rem;
    flex: 1 1 15rem;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .buttons {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    flex-wrap: wrap;
  }
  .buttons button {
    padding: 0.3rem 0.7rem;
  }
  .danger {
    color: var(--bad-fg);
    border-color: var(--bad-fg);
  }
  .tag {
    background: var(--surface-3);
    border-radius: 4px;
    padding: 0 0.35rem;
    margin-left: 0.3rem;
  }
  .small {
    font-size: 0.8rem;
  }
  .foot {
    margin: 0.9rem 0;
  }
  .ok-text {
    color: var(--ok-fg);
  }
  .warn-text {
    color: var(--warn-fg);
  }
  summary {
    cursor: pointer;
  }
  pre {
    background: var(--surface-2);
    border-radius: 8px;
    padding: 0.7rem 0.8rem;
    overflow-x: auto;
    font-family: var(--font-mono);
    font-size: 0.75rem;
  }
</style>
