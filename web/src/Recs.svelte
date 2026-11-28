<script lang="ts">
  import { api, ago, type RecConfig, type RecStatus, type RecUser, type RecUserInput } from "./api";

  let cfg = $state<RecConfig | null>(null);
  let status = $state<RecStatus | null>(null);
  let checking = $state(false);
  let error = $state("");
  let saved = $state("");
  let busy = $state(false);
  let editing = $state<number | null>(null);
  const blank = (): RecUserInput => ({
    navidrome_user: "",
    navidrome_password: "",
    listenbrainz_user: "",
    follow: ["weekly-exploration"],
  });
  let form = $state<RecUserInput>(blank());

  const label = (type: string) =>
    type
      .split("-")
      .map((w) => w[0].toUpperCase() + w.slice(1))
      .join(" ");

  async function load() {
    try {
      cfg = await api.recs();
      status = await api.recStatus();
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
  }
  load();

  $effect(() => {
    const t = setInterval(async () => {
      try {
        status = await api.recStatus();
      } catch {
        // the next round tries again
      }
    }, 5000);
    return () => clearInterval(t);
  });

  async function checkNow() {
    checking = true;
    try {
      await api.recCheck();
      setTimeout(() => (checking = false), 5000);
    } catch (e) {
      checking = false;
      error = (e as Error).message;
    }
  }

  const day = (iso: string) => new Date(iso).toLocaleDateString();

  function edit(u: RecUser) {
    editing = u.id;
    form = { navidrome_user: u.navidrome_user, navidrome_password: "", listenbrainz_user: u.listenbrainz_user, follow: [...u.follow] };
    saved = "";
  }

  function cancel() {
    editing = null;
    form = blank();
  }

  // run does one change, then shows what the server now holds
  async function run(what: string, f: () => Promise<unknown>) {
    busy = true;
    saved = "";
    try {
      await f();
      error = "";
      saved = what;
      await load();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  function saveUser(e: SubmitEvent) {
    e.preventDefault();
    run("User saved. Both accounts were checked.", async () => {
      await api.saveRecUser(form, editing ?? undefined);
      cancel();
    });
  }

  function saveSettings(e: SubmitEvent) {
    e.preventDefault();
    run("Settings saved.", () => api.saveRecSettings(cfg!.settings));
  }
</script>

<p><a href="#/">Back</a></p>
<h2>Recommendations</h2>
<p class="muted">
  Each user below gets the playlists ListenBrainz makes for them, copied into a public Navidrome playlist of their own.
</p>
{#if error}<p class="error">{error}</p>{/if}
{#if saved}<p class="ok">{saved}</p>{/if}

{#if cfg}
  {#if cfg.ready}
    <p class="error">Not set up yet: {cfg.ready}.</p>
  {/if}

  {#if status}
    <div class="heading">
      <h2>Now</h2>
      <button class="small" onclick={checkNow} disabled={checking || !status.on}
        >{checking ? "Checking" : "Check now"}</button
      >
    </div>
    <p class="muted">
      {#if !status.on}Off until a user is added.{:else if status.checked_at}ListenBrainz checked {ago(status.checked_at)}.{:else}ListenBrainz
        not checked yet.{/if}
      {status.provisional} on trial, {status.kept} kept, {status.trash} in the trash.
    </p>
    {#if status.unindexed}
      <p class="error">
        {status.unindexed} due {status.unindexed === 1 ? "file was" : "files were"} left alone because Navidrome does not
        know {status.unindexed === 1 ? "it" : "them"} under the same path. If that stays so, dredge and Navidrome see the
        library under different folders.
      </p>
    {/if}
    {#each status.users as u (u.id)}
      {#each u.playlists as p (p.type)}
        <div class="user">
          <span class="name">{label(p.type)} ({u.navidrome_user})</span>
          <span class="muted"
            >{p.name} · {p.synced} of {p.total} in Navidrome{#if p.synced_at} · synced {ago(p.synced_at)}{/if}</span
          >
        </div>
      {:else}
        <p class="muted">{u.navidrome_user}: no playlist found yet.</p>
      {/each}
    {/each}
    {#if status.due.length}
      <h2>{status.dry_run ? "Would be removed (dry run)" : "Will be removed"}</h2>
      <p class="muted">
        In no current playlist, not starred and not asked for. Star a track in Navidrome to keep it.
      </p>
      {#each status.due as d (d.path)}
        <div class="user">
          <span class="name">{d.path}</span>
          <span class="muted">after {day(d.expires_at)}</span>
        </div>
      {/each}
    {/if}
  {/if}

  <h2>Users</h2>
  {#each cfg.users as u (u.id)}
    <div class="user">
      <span class="name">{u.navidrome_user}</span>
      <span class="muted">ListenBrainz {u.listenbrainz_user} · {u.follow.map(label).join(", ")}</span>
      <button class="small" onclick={() => edit(u)}>Edit</button>
      <button class="small" disabled={busy} onclick={() => run("User removed.", () => api.removeRecUser(u.id))}
        >Remove</button
      >
    </div>
  {:else}
    <p class="muted">No users yet.</p>
  {/each}

  <form class="stack" onsubmit={saveUser}>
    <h3>{editing ? "Change user" : "Add a user"}</h3>
    <label>Navidrome username <input bind:value={form.navidrome_user} required autocomplete="off" /></label>
    <label
      >Navidrome password
      <input
        type="password"
        bind:value={form.navidrome_password}
        required={!editing}
        placeholder={editing ? "leave empty to keep the stored one" : ""}
        autocomplete="new-password"
      /></label
    >
    <label>ListenBrainz username <input bind:value={form.listenbrainz_user} required autocomplete="off" /></label>
    <fieldset>
      <legend>Playlists to follow</legend>
      {#each cfg.types as t (t)}
        <label class="check"><input type="checkbox" value={t} bind:group={form.follow} /> {label(t)}</label>
      {/each}
    </fieldset>
    <div class="row">
      <button disabled={busy || !!cfg.ready}>{busy ? "Checking" : "Save"}</button>
      {#if editing}<button type="button" class="plain" onclick={cancel}>Cancel</button>{/if}
    </div>
    <p class="muted">The password is stored encrypted and is never shown again.</p>
  </form>

  <h2>Settings</h2>
  <form class="stack" onsubmit={saveSettings}>
    <label
      >Days an unkept track stays after it left every playlist
      <input type="number" min="1" bind:value={cfg.settings.grace_days} required /></label
    >
    <label
      >Check ListenBrainz every
      <input bind:value={cfg.settings.check_interval} required placeholder="6h" /></label
    >
    <label class="check"
      ><input type="checkbox" bind:checked={cfg.settings.dry_run} /> Dry run: only log what would be removed</label
    >
    <div class="row"><button disabled={busy}>Save settings</button></div>
  </form>
{/if}

<style>
  h3 {
    margin: 0;
    font-size: 1rem;
  }
  .user {
    display: grid;
    grid-template-columns: 1fr 2fr auto auto;
    gap: 0.6rem;
    align-items: center;
    padding: 0.5rem 0.8rem;
    margin-bottom: 0.3rem;
    background: #1b1b1b;
    border-radius: 6px;
  }
  .heading {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
  }
  .stack {
    display: flex;
    flex-direction: column;
    gap: 0.7rem;
    margin: 1rem 0;
    padding: 0.9rem;
    background: #1b1b1b;
    border-radius: 6px;
  }
  label {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.85rem;
    color: #bbb;
  }
  label.check {
    flex-direction: row;
    align-items: center;
    gap: 0.5rem;
  }
  fieldset {
    border: 1px solid #333;
    border-radius: 6px;
    display: flex;
    gap: 1rem;
    flex-wrap: wrap;
  }
  legend {
    font-size: 0.85rem;
    color: #bbb;
  }
  input:not([type="checkbox"]) {
    padding: 0.5rem 0.7rem;
    background: #1e1e1e;
    color: inherit;
    border: 1px solid #333;
    border-radius: 6px;
  }
  .row {
    display: flex;
    gap: 0.5rem;
  }
  button {
    padding: 0.5rem 1rem;
    background: #3a7;
    color: #fff;
    border: 0;
    border-radius: 6px;
    cursor: pointer;
  }
  button.small {
    padding: 0.3rem 0.8rem;
  }
  button.plain {
    background: #333;
  }
  button:disabled {
    opacity: 0.5;
    cursor: default;
  }
  h2 {
    font-size: 0.85rem;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: #9a9a9a;
    margin: 1.8rem 0 0.5rem;
  }
  .name {
    font-weight: 500;
  }
  .muted {
    color: #9a9a9a;
    font-size: 0.85rem;
  }
  .error {
    color: #cf6679;
  }
  .ok {
    color: #3a7;
  }
</style>
