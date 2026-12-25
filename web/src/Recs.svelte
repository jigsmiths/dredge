<script lang="ts">
  import { api, ago, type RecConfig, type RecStatus, type RecUser, type RecUserInput } from "./api";
  import { confirm } from "@ui-sdk/svelte/alert-dialog";
  import { Button } from "@ui-sdk/svelte/button";
  import { Checkbox, CheckboxGroup, CheckboxIndicator } from "@ui-sdk/svelte/checkbox";
  import { Dialog, DialogBackdrop, DialogClose, DialogContent, DialogTitle } from "@ui-sdk/svelte/dialog";
  import { Field, FieldDescription, FieldLabel, FieldLegend, FieldSet } from "@ui-sdk/svelte/field";
  import { Input } from "@ui-sdk/svelte/input";
  import { PasswordInput, PasswordInputControl, PasswordInputToggle } from "@ui-sdk/svelte/password-input";
  import Loading from "./Loading.svelte";

  let cfg = $state<RecConfig | null>(null);
  let status = $state<RecStatus | null>(null);
  let checking = $state(false);
  let error = $state("");
  let saved = $state("");
  let busy = $state(false);
  let formOpen = $state(false);
  let editing = $state<RecUser | null>(null);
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

  const playlist = (u: RecUser, type: string) =>
    status?.users.find((s) => s.id === u.id)?.playlists.find((p) => p.type === type);

  const title = (path: string) => path.slice(path.lastIndexOf("/") + 1).replace(/\.[^.]+$/, "");
  const folder = (path: string) => path.slice(0, Math.max(0, path.lastIndexOf("/")));

  function leaves(iso: string): string {
    const days = Math.ceil((new Date(iso).getTime() - Date.now()) / 86_400_000);
    if (days <= 0) return "at the next check";
    return days === 1 ? "tomorrow" : `in ${days} days`;
  }

  function openForm(u: RecUser | null) {
    editing = u;
    form = u
      ? { navidrome_user: u.navidrome_user, navidrome_password: "", listenbrainz_user: u.listenbrainz_user, follow: [...u.follow] }
      : blank();
    saved = "";
    error = "";
    formOpen = true;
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
    run("Listener saved. Both accounts were checked.", async () => {
      await api.saveRecUser(form, editing?.id);
      formOpen = false;
    });
  }

  async function removeUser(u: RecUser) {
    const yes = await confirm({
      title: `Remove ${u.navidrome_user}?`,
      description: "Their playlists stop syncing. Tracks already downloaded stay in the library.",
      confirmLabel: "Remove",
    });
    if (yes) run("Listener removed.", () => api.removeRecUser(u.id));
  }
</script>

<div class="heading top">
  <h1>Recommendations</h1>
  {#if cfg}
    <div class="actions">
      <Button data-variant="solid" onclick={() => openForm(null)}>Add a listener</Button>
      <Button onclick={checkNow} disabled={checking || !status?.on}>
        {#if checking}<span class="spinner" aria-hidden="true"></span>Checking{:else}Check now{/if}
      </Button>
    </div>
  {/if}
</div>
<p class="muted">
  Each listener gets the playlists they follow as a public Navidrome playlist, new every Monday.
  {#if status}
    {#if !status.on}Off until a listener is added.{:else if status.checked_at}ListenBrainz checked {ago(status.checked_at)}.{:else}ListenBrainz
      not checked yet.{/if}
  {/if}
</p>
{#if error && !formOpen}<p class="error" role="alert">{error}</p>{/if}
{#if saved}<p class="ok" role="status">{saved}</p>{/if}

{#if cfg}
  {#if cfg.ready}
    <p class="error">Not set up yet: {cfg.ready}.</p>
  {/if}

  {#each cfg.users as u (u.id)}
    <section class="listener">
      <div>
        <h2>{u.navidrome_user}</h2>
        <p class="muted">{u.listenbrainz_user} on ListenBrainz</p>
        <div class="actions">
          <Button aria-label="Edit {u.navidrome_user}" onclick={() => openForm(u)}>Edit</Button>
          <Button
            aria-label="Remove {u.navidrome_user}"
            data-variant="destructive"
            disabled={busy}
            onclick={() => removeUser(u)}>Remove</Button
          >
        </div>
      </div>
      <div>
        {#each u.follow as type (type)}
          {@const p = playlist(u, type)}
          <div class="row mix">
            <span class="name">{label(type)}</span>
            {#if p}
              <span class="muted"
                >{p.synced} of {p.total} tracks in Navidrome{#if p.synced_at}, synced {ago(p.synced_at)}{/if}</span
              >
              <span class="strip" aria-hidden="true"><i style:width="{p.total ? (100 * p.synced) / p.total : 0}%"></i></span>
              <Button
                aria-label="Rebuild {label(type)} for {u.navidrome_user}"
                disabled={busy}
                onclick={() =>
                  run("A new mix is being picked. The playlist stays as it is if nothing new is found.", () =>
                    api.recRebuild(u.id, type),
                  )}>Rebuild</Button
              >
            {:else}
              <span class="muted">Not made yet</span>
            {/if}
          </div>
        {:else}
          <p class="muted">Follows no playlists.</p>
        {/each}
      </div>
    </section>
  {:else}
    <p class="empty">No listeners yet. Add one to get a weekly playlist from their ListenBrainz listens.</p>
  {/each}

  {#if status}
    <section class="leaving">
      <h2>Leaving soon</h2>
      {#if status.dry_run}
        <p class="error">Dry run is on, so dredge removes nothing. These tracks would leave.</p>
      {/if}
      <p class="muted explain">
        {#if status.due.length}
          These tracks are in no current playlist, not starred and not asked for. Star a track in Navidrome to keep it. A
          star on the album or artist, a rating or a place in your own playlist does not keep it.
        {:else}
          Nothing is about to be removed.
        {/if}
      </p>
      {#if status.unindexed}
        <p class="error">
          {status.unindexed} due {status.unindexed === 1 ? "file was" : "files were"} left alone because Navidrome does not
          know {status.unindexed === 1 ? "it" : "them"} under the same path. If that stays so, dredge and Navidrome see the
          library under different folders.
        </p>
      {/if}
      {#each status.due as d (d.path)}
        <div class="row due">
          <span class="name">{title(d.path)}</span>
          <span class="muted">{folder(d.path)}</span>
          <span class="when">{leaves(d.expires_at)}</span>
        </div>
      {/each}
      <p class="muted counts">
        {status.provisional} not yet kept, {status.kept} kept, {status.trash} in the trash.
      </p>
    </section>
  {/if}
{:else if !error}
  <Loading label="Loading recommendations" />
{/if}

<Dialog bind:open={formOpen}>
  <DialogBackdrop />
  <DialogContent class="listener-form">
    <DialogTitle>{editing ? `Change ${editing.navidrome_user}` : "Add a listener"}</DialogTitle>
    <form onsubmit={saveUser}>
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
      <Field>
        <FieldLabel>ListenBrainz username</FieldLabel>
        <Input bind:value={form.listenbrainz_user} required autocomplete="off" />
      </Field>
      <FieldSet>
        <FieldLegend>Playlists to follow</FieldLegend>
        <CheckboxGroup bind:value={form.follow}>
          {#each cfg?.types ?? [] as t (t)}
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
      {#if error}<p class="error" role="alert">{error}</p>{/if}
      <div class="actions">
        <Button type="submit" data-variant="solid" disabled={busy || !!cfg?.ready} focusableWhenDisabled>
          {#if busy}<span class="spinner" aria-hidden="true"></span>Checking{:else}Save{/if}
        </Button>
        <DialogClose>Cancel</DialogClose>
      </div>
    </form>
  </DialogContent>
</Dialog>

<style>
  .top {
    margin-bottom: 0.5rem;
  }
  .listener {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 2.6fr);
    gap: 0.75rem 2rem;
    margin-top: 1.5rem;
    padding-top: 1.25rem;
    border-top: 1.5px solid var(--ui-foreground);
  }
  .listener h2 {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .listener .actions {
    margin-top: 0.75rem;
  }
  .listener .row:first-child {
    padding-top: 0;
    border-top: 0;
  }
  .mix {
    grid-template-columns: minmax(0, 1fr) auto;
  }
  .mix > :not(:global([data-slot="button"])) {
    grid-column: 1;
  }
  .mix > :global([data-slot="button"]) {
    grid-column: 2;
    grid-row: 1 / span 3;
  }
  .strip {
    height: 0.5rem;
    max-width: 26rem;
    margin-top: 0.2rem;
    border-bottom: 1.5px solid var(--ui-border);
  }
  .strip i {
    display: block;
    height: 100%;
    background: var(--deep);
  }
  .empty {
    margin-top: 1.5rem;
  }
  .leaving {
    margin-top: 2.5rem;
    border-top: 1.5px solid var(--ui-foreground);
  }
  .leaving h2 {
    margin-top: 1.25rem;
  }
  .explain {
    max-width: 65ch;
    margin-bottom: 0.75rem;
  }
  .due {
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto;
  }
  .when {
    font-style: italic;
  }
  .counts {
    margin-top: 1rem;
  }
  form {
    display: grid;
    gap: 1.1rem;
  }
  @media (max-width: 600px) {
    .listener {
      grid-template-columns: minmax(0, 1fr);
    }
    .due {
      grid-template-columns: minmax(0, 1fr) auto;
    }
    .due .muted {
      grid-row: 2;
    }
  }
</style>
