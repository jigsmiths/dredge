<script lang="ts">
  import {
    ago,
    api,
    apiKey,
    every,
    minutesFromGoDuration,
    type RecSettings,
    type SessionStatus,
    type WantSettings,
  } from "./api";
  import { Button } from "@ui-sdk/svelte/button";
  import { Field, FieldControl, FieldDescription, FieldLabel } from "@ui-sdk/svelte/field";
  import {
    NumberInput,
    NumberInputControl,
    NumberInputDecrement,
    NumberInputGroup,
    NumberInputIncrement,
  } from "@ui-sdk/svelte/number-input";
  import { Switch, SwitchThumb } from "@ui-sdk/svelte/switch";
  import AddDevice from "./AddDevice.svelte";
  import Loading from "./Loading.svelte";

  let {
    version,
    session,
    onrenew,
    onchange,
    onfail,
  }: {
    version: string;
    session: SessionStatus;
    onrenew: () => void;
    onchange: () => Promise<void>;
    onfail: (e: unknown) => void;
  } = $props();

  let key = $state(apiKey.get());
  let adding = $state(false);

  const sessionLine = $derived.by(() => {
    switch (session.state) {
      case "valid":
        return `Valid until ${new Date(session.expires!).toLocaleString()}.`;
      case "expired":
        return `Expired ${ago(session.expires)}. Downloads come from Soulseek.`;
      case "rejected":
        return "Monochrome refused the session. Downloads come from Soulseek.";
      case "none":
        return "There is no session. Downloads come from Soulseek.";
    }
  });

  async function forget() {
    apiKey.clear();
    key = "";
    adding = false;
    await onchange();
  }

  async function removeSession() {
    try {
      await api.clearSession();
      await onchange();
    } catch (e) {
      onfail(e);
    }
  }

  const onRequest = "on-request";
  const usual = [60, 360, 720, 1440];

  let recs = $state<RecSettings | null>(null);
  let want = $state<WantSettings | null>(null);
  let error = $state("");
  let saved = $state(false);
  let busy = $state(false);

  const release = $derived(version.match(/^v?(\d+\.\d+\.\d+)$/)?.[1]);
  const choices = (interval: string) =>
    [...new Set([...usual, minutesFromGoDuration(interval)])].sort((a, b) => a - b);

  async function load() {
    try {
      const [config, wantSettings] = await Promise.all([api.recs(), api.wantSettings()]);
      recs = config.settings;
      want = wantSettings;
    } catch (e) {
      error = (e as Error).message;
    }
  }
  load();

  function chooseWant(choice: string) {
    want = choice === onRequest ? { ...want!, scheduled: false } : { scheduled: true, check_interval: `${choice}m` };
  }

  async function save(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    saved = false;
    error = "";
    try {
      await api.saveRecSettings(recs!);
      await api.saveWantSettings(want!);
      saved = true;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<h1>Settings</h1>

<section class="group">
  <h2>This browser</h2>
  <div class="fields">
    {#if key}
      <p>Unlocked with the API key, which is kept in this browser.</p>
      <div class="actions">
        <Button data-variant="solid" aria-expanded={adding} onclick={() => (adding = !adding)}>Add a device</Button>
        <Button onclick={forget}>Forget the key here</Button>
      </div>
      {#if adding}<AddDevice apiKey={key} />{/if}
    {:else}
      <p>The server has no API key. Anyone who can reach dredge can use it.</p>
    {/if}
  </div>
</section>

<section class="group">
  <h2>Monochrome session</h2>
  <div class="fields">
    <p>{sessionLine}</p>
    <p class="muted">Everyone shares it. Renew it from one browser, about every 12 hours.</p>
    <div class="actions">
      <Button data-variant="solid" onclick={onrenew}>Renew session</Button>
      {#if session.state !== "none"}<Button onclick={removeSession}>Remove session</Button>{/if}
    </div>
  </div>
</section>

{#if recs && want}
  <form onsubmit={save}>
    <section class="group">
      <h2>Wanted tracks</h2>
      <div class="fields">
        <Field>
          <FieldLabel>Look for wanted tracks</FieldLabel>
          <FieldControl>
            {#snippet render({ props })}
              <select
                {...props}
                value={want!.scheduled ? String(minutesFromGoDuration(want!.check_interval)) : onRequest}
                onchange={(e) => chooseWant(e.currentTarget.value)}
              >
                {#each choices(want!.check_interval) as m (m)}<option value={String(m)}>{every(m)}</option>{/each}
                <option value={onRequest}>Only when I ask</option>
              </select>
            {/snippet}
          </FieldControl>
        </Field>
      </div>
    </section>

    <section class="group">
      <h2>Recommendations</h2>
      <div class="fields">
        <Field>
          <FieldLabel>Days to keep</FieldLabel>
          <NumberInput bind:value={recs.grace_days} min={1} required>
            <NumberInputGroup>
              <NumberInputDecrement aria-label="Fewer days" />
              <NumberInputControl />
              <NumberInputIncrement aria-label="More days" />
            </NumberInputGroup>
          </NumberInput>
          <FieldDescription>How long a track nobody starred stays after it left every playlist.</FieldDescription>
        </Field>
        <Field>
          <FieldLabel>Check ListenBrainz</FieldLabel>
          <FieldControl>
            {#snippet render({ props })}
              <select
                {...props}
                value={String(minutesFromGoDuration(recs!.check_interval))}
                onchange={(e) => (recs!.check_interval = `${e.currentTarget.value}m`)}
              >
                {#each choices(recs!.check_interval) as m (m)}<option value={String(m)}>{every(m)}</option>{/each}
              </select>
            {/snippet}
          </FieldControl>
        </Field>
        <Field class="toggle">
          <div>
            <FieldLabel>Dry run</FieldLabel>
            <FieldDescription>Log what would be removed, and remove nothing.</FieldDescription>
          </div>
          <Switch bind:checked={recs.dry_run}><SwitchThumb /></Switch>
        </Field>
      </div>
    </section>

    <div class="actions save">
      <Button type="submit" data-variant="solid" disabled={busy} focusableWhenDisabled>Save settings</Button>
      {#if saved}<p class="ok" role="status">Settings saved.</p>{/if}
    </div>
  </form>
{:else if !error}
  <Loading label="Loading settings" />
{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}

{#if version}
  <p class="muted version">
    dredge
    <a
      href={release && `https://github.com/jigsmiths/dredge/releases/tag/v${release}`}
      target="_blank"
      rel="noopener noreferrer">{version}</a
    >
  </p>
{/if}

<style>
  .group {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 2fr);
    gap: 1rem 2rem;
    margin-top: 1.5rem;
    padding: 1.5rem 0 0.5rem;
    border-top: 1.5px solid var(--ui-foreground);
  }
  .group h2 {
    margin: 0;
  }
  .fields {
    display: grid;
    gap: 1.25rem;
    max-width: 26rem;
  }
  .fields :global(.toggle) {
    flex-direction: row;
    justify-content: space-between;
    align-items: center;
  }
  .save {
    align-items: center;
    margin-top: 1.5rem;
  }
  .version {
    margin-top: 2.5rem;
  }
  @media (max-width: 600px) {
    .group {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
