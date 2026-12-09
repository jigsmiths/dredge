<script lang="ts">
  import { api, ago, type RecConfig, type RecStatus, type RecUser, type RecUserInput, type WantSettings } from "./api";
  import { confirm } from "@ui-sdk/svelte/alert-dialog";
  import { Button } from "@ui-sdk/svelte/button";
  import { Checkbox, CheckboxGroup, CheckboxIndicator } from "@ui-sdk/svelte/checkbox";
  import { Field, FieldDescription, FieldLabel, FieldLegend, FieldSet } from "@ui-sdk/svelte/field";
  import { Input } from "@ui-sdk/svelte/input";
  import {
    NumberInput,
    NumberInputControl,
    NumberInputDecrement,
    NumberInputGroup,
    NumberInputIncrement,
  } from "@ui-sdk/svelte/number-input";
  import { PasswordInput, PasswordInputControl, PasswordInputToggle } from "@ui-sdk/svelte/password-input";
  import { Switch, SwitchThumb } from "@ui-sdk/svelte/switch";
  import Loading from "./Loading.svelte";

  let cfg = $state<RecConfig | null>(null);
  let want = $state<WantSettings | null>(null);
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
    follow: ["weekly-discovery"],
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
      want = await api.wantSettings();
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
      } catch {}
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

  async function removeUser(u: RecUser) {
    const yes = await confirm({
      title: `Remove ${u.navidrome_user}?`,
      description: "Their playlists stop syncing. Tracks already downloaded stay in the library.",
      confirmLabel: "Remove",
    });
    if (yes) run("User removed.", () => api.removeRecUser(u.id));
  }

  function saveSettings(e: SubmitEvent) {
    e.preventDefault();
    run("Settings saved.", async () => {
      await api.saveRecSettings(cfg!.settings);
      if (want) await api.saveWantSettings(want);
    });
  }
</script>

<p class="muted intro">
  Each user below gets the playlists they follow, copied into a public Navidrome playlist of their own.
</p>
{#if error}<p class="error">{error}</p>{/if}
{#if saved}<p class="ok" role="status">{saved}</p>{/if}

{#if cfg}
  {#if cfg.ready}
    <p class="error">Not set up yet: {cfg.ready}.</p>
  {/if}

  {#if status}
    <div class="heading">
      <h2>Now</h2>
      <Button onclick={checkNow} disabled={checking || !status.on}>
        {#if checking}<span class="spinner" aria-hidden="true"></span>Checking{:else}Check now{/if}
      </Button>
    </div>
    <p class="muted">
      {#if !status.on}Off until a user is added.{:else if status.checked_at}ListenBrainz checked {ago(status.checked_at)}.{:else}ListenBrainz
        not checked yet.{/if}
      {status.provisional} not yet kept, {status.kept} kept, {status.trash} in the trash.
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
        <div class="row mix">
          <span class="name">{label(p.type)} ({u.navidrome_user})</span>
          <span class="muted"
            >{p.name} · {p.synced} of {p.total} in Navidrome{#if p.synced_at} · synced {ago(p.synced_at)}{/if}</span
          >
          <Button
            aria-label="Rebuild {label(p.type)} ({u.navidrome_user})"
            disabled={busy}
            onclick={() =>
              run("A new mix is being picked. The playlist stays as it is if nothing new is found.", () =>
                api.recRebuild(u.id, p.type),
              )}>Rebuild</Button
          >
        </div>
      {:else}
        <p class="muted">{u.navidrome_user}: no playlist found yet.</p>
      {/each}
    {/each}
    {#if status.due.length}
      <h2>{status.dry_run ? "Would be removed (dry run)" : "Will be removed"}</h2>
      <p class="muted">
        In no current playlist, not starred and not asked for. Star a track in Navidrome to keep it. A star on the
        album or artist, a rating or a place in your own playlist does not keep it.
      </p>
      {#each status.due as d (d.path)}
        <div class="row pl">
          <span class="name path">{d.path}</span>
          <span class="muted">after {day(d.expires_at)}</span>
        </div>
      {/each}
    {/if}
  {/if}

  <h2>Users</h2>
  {#each cfg.users as u (u.id)}
    <div class="row user">
      <span class="name">{u.navidrome_user}</span>
      <span class="muted">ListenBrainz {u.listenbrainz_user} · {u.follow.map(label).join(", ")}</span>
      <Button onclick={() => edit(u)}>Edit</Button>
      <Button data-variant="destructive" disabled={busy} onclick={() => removeUser(u)}>Remove</Button>
    </div>
  {:else}
    <p class="muted">No users yet.</p>
  {/each}

  <form class="panel" onsubmit={saveUser}>
    <FieldSet>
      <FieldLegend>{editing ? "Change user" : "Add a user"}</FieldLegend>
      <div class="pair">
        <Field>
          <FieldLabel>Navidrome username</FieldLabel>
          <Input bind:value={form.navidrome_user} required autocomplete="off" />
        </Field>
        <Field>
          <FieldLabel>Navidrome password</FieldLabel>
          <PasswordInput bind:value={form.navidrome_password} autoComplete="new-password">
            <PasswordInputControl required={!editing} />
            <PasswordInputToggle aria-label="Show password" />
          </PasswordInput>
          <FieldDescription
            >{editing ? "Leave empty to keep the stored one." : "Stored encrypted and never shown again."}</FieldDescription
          >
        </Field>
      </div>
      <Field>
        <FieldLabel>ListenBrainz username</FieldLabel>
        <Input bind:value={form.listenbrainz_user} required autocomplete="off" />
      </Field>
    </FieldSet>
    <FieldSet>
      <FieldLegend>Playlists to follow</FieldLegend>
      <CheckboxGroup bind:value={form.follow}>
        {#each cfg.types as t (t)}
          <label data-slot="label">
            <Checkbox value={t}><CheckboxIndicator /></Checkbox>
            {label(t)}
          </label>
        {/each}
      </CheckboxGroup>
      <FieldDescription>
        dredge makes Weekly Discovery itself each week: one song each by about 50 artists
        like the ones you played this month, leaving out artists you played lately and songs it suggested before.
        Release Radar takes one song from each new release of the last 30 days by artists you listen to and artists like them.
      </FieldDescription>
    </FieldSet>
    <div class="actions">
      <Button type="submit" data-variant="solid" disabled={busy || !!cfg.ready} focusableWhenDisabled>
        {#if busy}<span class="spinner" aria-hidden="true"></span>Checking{:else}Save{/if}
      </Button>
      {#if editing}<Button onclick={cancel}>Cancel</Button>{/if}
    </div>
  </form>

  <h2>Settings</h2>
  <form class="panel" onsubmit={saveSettings}>
    <Field>
      <FieldLabel>Days to keep</FieldLabel>
      <NumberInput bind:value={cfg.settings.grace_days} min={1} required>
        <NumberInputGroup>
          <NumberInputDecrement aria-label="Fewer days" />
          <NumberInputControl />
          <NumberInputIncrement aria-label="More days" />
        </NumberInputGroup>
      </NumberInput>
      <FieldDescription>How long an unkept track stays after it left every playlist.</FieldDescription>
    </Field>
    <Field>
      <FieldLabel>Check ListenBrainz every</FieldLabel>
      <Input bind:value={cfg.settings.check_interval} required placeholder="6h" />
      <FieldDescription>A duration like 6h or 30m.</FieldDescription>
    </Field>
    {#if want}
      <Field class="toggle">
        <div>
          <FieldLabel>Look for wanted tracks on a schedule</FieldLabel>
          <FieldDescription>When off, dredge looks only when asked.</FieldDescription>
        </div>
        <Switch bind:checked={want.scheduled}><SwitchThumb /></Switch>
      </Field>
      <Field>
        <FieldLabel>Look for wanted tracks every</FieldLabel>
        <Input bind:value={want.check_interval} required placeholder="24h" disabled={!want.scheduled} />
        <FieldDescription>A duration like 6h or 30m.</FieldDescription>
      </Field>
    {/if}
    <Field class="toggle">
      <div>
        <FieldLabel>Dry run</FieldLabel>
        <FieldDescription>Only log what would be removed.</FieldDescription>
      </div>
      <Switch bind:checked={cfg.settings.dry_run}><SwitchThumb /></Switch>
    </Field>
    <div class="actions"><Button type="submit" data-variant="solid" disabled={busy}>Save settings</Button></div>
  </form>
{:else if !error}
  <Loading label="Loading recommendations" />
{/if}

<style>
  .intro {
    margin-top: 1.2rem;
  }
  .pl {
    grid-template-columns: 1fr 2fr;
  }
  .mix {
    grid-template-columns: 1fr 2fr auto;
  }
  .user {
    grid-template-columns: 1fr 2fr auto auto;
  }
  .pair {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.8rem;
  }
  .panel :global(.toggle) {
    flex-direction: row;
    justify-content: space-between;
    align-items: center;
  }
  .path {
    white-space: normal;
    overflow-wrap: anywhere;
  }
  @media (max-width: 600px) {
    .pl,
    .pair {
      grid-template-columns: 1fr;
    }
    .mix {
      grid-template-columns: 1fr auto;
    }
    .user {
      grid-template-columns: 1fr auto auto;
    }
    .mix .muted,
    .user .muted {
      grid-row: 2;
      grid-column: 1 / -1;
    }
  }
</style>
