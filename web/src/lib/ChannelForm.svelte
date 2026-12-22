<script lang="ts">
  import { api, type Notifications, type NotificationChannel, type NotificationService } from './api'

  // Adds a channel, or connects an existing one again. What is typed here goes to the
  // server once; it is never shown again.

  let {
    channels,
    replace,
    onsaved,
    oncancel,
  }: {
    channels: NotificationChannel[]
    replace?: string
    onsaved: (n: Notifications, name: string) => void
    oncancel: () => void
  } = $props()

  const popular = ['tgram', 'discord', 'whatsapp', 'signal', 'slack', 'ntfy', 'pover', 'gotify', 'matrix', 'gchat', 'mailto', 'json']

  // Where a first-time user finds the values, in one line.
  const hints: Record<string, string> = {
    tgram:
      'In Telegram, write to @BotFather to create a bot and copy its token. Then send your bot any message. Without a chat ID, notifications go to you.',
    discord:
      'In your server: channel settings → Integrations → Webhooks → Copy webhook URL. Go back and paste it under “I have a webhook link”, or copy its last two parts here: the ID, then the token.',
    ntfy: 'Install the ntfy app and subscribe to a topic. Choose one nobody can guess: anyone who knows it can read it.',
    whatsapp: 'Needs a WhatsApp Business account with Meta: the access token and phone number ID are in its developer page.',
    signal: 'Needs your own signal-cli-rest-api server.',
    gotify: 'In Gotify: Apps → Create application, then copy its token.',
    json: 'Sends each notification as JSON to an address of yours.',
  }

  let services = $state<NotificationService[] | null>(null)
  let error = $state('')
  let search = $state('')
  let service = $state<NotificationService | null>(null)
  let direct = $state(false)
  let address = $state('')
  let method = $state(0)
  let insecure = $state(false)
  let values = $state<Record<string, string>>({})
  let name = $state('')
  let tags = $state('')
  let saving = $state(false)

  $effect(() => {
    api
      .get<{ services: NotificationService[] }>('/api/notifications/services')
      .then((r) => (services = r.services))
      .catch((e) => (error = (e as Error).message))
  })

  const shown = $derived.by(() => {
    const q = search.trim().toLowerCase()
    if (!services) return []
    if (!q) return popular.flatMap((id) => services!.filter((s) => s.id === id))
    return services.filter((s) => s.name.toLowerCase().includes(q) || s.id.includes(q))
  })
  const fields = $derived(service?.methods[method]?.fields ?? [])
  const required = $derived(fields.filter((f) => f.required))
  const optional = $derived(fields.filter((f) => !f.required))

  function freeName(base: string) {
    const slug = base.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 24) || 'channel'
    let n = slug
    for (let i = 2; channels.some((c) => c.name === n); i++) n = `${slug}-${i}`
    return n
  }

  function pick(s: NotificationService | null) {
    service = s
    direct = !s
    method = 0
    insecure = false
    values = {}
    address = ''
    error = ''
    name = replace ?? freeName(s ? s.name : 'webhook')
  }

  function back() {
    service = null
    direct = false
    error = ''
  }

  function methodLabel(m: NotificationService['methods'][number]) {
    return m.fields.filter((f) => f.required).map((f) => f.label).join(' + ')
  }

  async function save() {
    saving = true
    error = ''
    try {
      const body: Record<string, unknown> = { name, create: !replace }
      if (service) body.connection = { service: service.id, method, insecure, values: $state.snapshot(values) }
      else body.address = address
      if (!replace) body.tags = tags.toLowerCase().split(/[\s,]+/).filter(Boolean)
      onsaved(await api.post<Notifications>('/api/notifications/channels', body), name)
    } catch (e) {
      error = (e as Error).message
    } finally {
      saving = false
    }
  }
</script>

{#snippet field(f: (typeof fields)[number])}
  <label>
    <span>{f.label}{#if !f.required}{" "}<span class="subtle">(optional)</span>{/if}</span>
    {#if f.options?.length}
      <select bind:value={values[f.key]}>
        {#if !f.required}<option value=""></option>{/if}
        {#each f.options as o (o)}<option>{o}</option>{/each}
      </select>
    {:else}
      <input
        type={f.secret ? 'password' : 'text'}
        bind:value={values[f.key]}
        autocomplete={f.secret ? 'new-password' : 'off'}
        spellcheck="false"
        placeholder={f.list ? 'Separate several with commas' : ''}
      />
    {/if}
  </label>
{/snippet}

<div class="box">
  {#if !service && !direct}
    <div class="head">
      <h3>{replace ? `Connect “${replace}” again` : 'Where should notifications go?'}</h3>
      <button type="button" onclick={oncancel}>Cancel</button>
    </div>
    {#if services}
      <input
        class="search"
        type="search"
        placeholder={`Search ${services.length} services`}
        aria-label="Search services"
        bind:value={search}
      />
      <div class="services">
        {#each shown as s (s.id)}<button type="button" onclick={() => pick(s)}>{s.name}</button>{/each}
      </div>
      {#if !shown.length}<p class="subtle">No service matches “{search}”.</p>{/if}
      <p class="small">
        <button type="button" class="link" onclick={() => pick(null)}>I have a webhook link or an Apprise address</button>
      </p>
    {:else if !error}
      <p class="subtle">Loading services…</p>
    {/if}
    {#if error}<p class="error">{error}</p>{/if}
  {:else}
    <form onsubmit={(e) => { e.preventDefault(); save() }}>
      <div class="head">
        <h3>{service?.name ?? 'Webhook link or Apprise address'}</h3>
        <button type="button" onclick={back}>Back</button>
      </div>
      {#if service}
        {#if hints[service.id]}<p class="small muted">{hints[service.id]}</p>{/if}
        {#if service.help}
          <p class="small"><a href={service.help} target="_blank" rel="noopener noreferrer">How to set up {service.name}</a></p>
        {/if}
        {#if service.methods.length > 1}
          <label>
            <span>Connect with</span>
            <select bind:value={method} onchange={() => (values = {})}>
              {#each service.methods as m, i (i)}<option value={i}>{methodLabel(m)}</option>{/each}
            </select>
          </label>
        {/if}
        {#each required as f (f.key)}{@render field(f)}{/each}
        {#if optional.length > 3}
          <details>
            <summary>More options</summary>
            <div class="fields">{#each optional as f (f.key)}{@render field(f)}{/each}</div>
          </details>
        {:else}
          {#each optional as f (f.key)}{@render field(f)}{/each}
        {/if}
        {#if service.secure}
          <label class="check"><input type="checkbox" bind:checked={() => !insecure, (v) => (insecure = !v)} /> Use a secure connection (TLS)</label>
        {/if}
      {:else}
        <label>
          <span>Address</span>
          <input type="password" bind:value={address} autocomplete="new-password" spellcheck="false" />
        </label>
        <p class="small muted">
          Paste a link from Discord, Slack or another service, or an
          <a href="https://appriseit.com/services/" target="_blank" rel="noopener noreferrer">Apprise address</a>.
        </p>
      {/if}
      {#if !replace}
        <label>
          <span>Name</span>
          <input bind:value={name} maxlength="32" spellcheck="false" autocomplete="off" />
          <span class="subtle small">Lowercase letters, digits, - and _</span>
        </label>
        <label>
          <span>Tags <span class="subtle">(optional)</span></span>
          <input bind:value={tags} spellcheck="false" autocomplete="off" placeholder="urgent, backup" />
          <span class="subtle small">An app can send only to channels with a given tag.</span>
        </label>
      {/if}
      {#if error}<p class="error" role="alert">{error}</p>{/if}
      <div class="row">
        <button class="primary" type="submit" disabled={saving || !name.trim() || (direct && !address.trim())}>
          {saving ? 'Saving…' : 'Save and send a test'}
        </button>
        <button type="button" onclick={oncancel} disabled={saving}>Cancel</button>
      </div>
    </form>
  {/if}
</div>

<style>
  .box {
    background: var(--surface-sunken);
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 0.9rem 1rem;
    margin-top: 0.9rem;
  }
  .head,
  .row {
    display: flex;
    gap: 0.6rem;
    align-items: center;
    flex-wrap: wrap;
  }
  .head {
    justify-content: space-between;
    margin-bottom: 0.7rem;
  }
  h3 {
    margin: 0;
    font-size: 0.9rem;
  }
  form,
  .fields {
    display: grid;
    gap: 0.75rem;
  }
  form {
    max-width: 30rem;
  }
  form p {
    margin: 0;
  }
  label {
    display: grid;
    gap: 0.25rem;
  }
  label.check {
    display: flex;
    align-items: center;
    gap: 0.45rem;
  }
  .search {
    width: 100%;
    max-width: 24rem;
  }
  .services {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(11rem, 1fr));
    gap: 0.5rem;
    margin-top: 0.75rem;
    max-height: 19rem;
    overflow-y: auto;
  }
  .services button {
    text-align: left;
  }
  .link {
    border: none;
    background: none;
    color: var(--primary);
    padding: 0;
  }
  .link:hover:not(:disabled) {
    background: none;
    text-decoration: underline;
  }
  summary {
    cursor: pointer;
    margin-bottom: 0.6rem;
  }
  .small {
    font-size: 0.8rem;
  }
</style>
