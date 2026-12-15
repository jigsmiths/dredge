<script lang="ts">
  import { untrack } from "svelte";
  import { api, Unauthorized, type SessionStatus } from "./api";
  import { Button } from "@ui-sdk/svelte/button";
  import { Field, FieldDescription, FieldLabel } from "@ui-sdk/svelte/field";
  import { PasswordInput, PasswordInputControl, PasswordInputToggle } from "@ui-sdk/svelte/password-input";

  let {
    onfail,
    handoff = "",
    onhandled = () => {},
  }: { onfail: (e: unknown) => void; handoff?: string; onhandled?: () => void } = $props();

  let status = $state<SessionStatus | null>(null);
  let pasting = $state(false);
  let pasted = $state("");
  let error = $state("");
  let note = $state("");

  const until = $derived(status?.expires ? new Date(status.expires).toLocaleString() : "");
  const summary = $derived.by(() => {
    switch (status?.state) {
      case "valid":
        return `Monochrome session valid until ${until}.`;
      case "expired":
        return `Monochrome session expired at ${until}. Downloads go to Soulseek.`;
      case "rejected":
        return "Monochrome refused the session. Downloads go to Soulseek.";
      case "none":
        return "No Monochrome session. Downloads go to Soulseek.";
    }
    return "";
  });

  const noSessionYet = "No Monochrome session here yet. Play a track on monochrome.st, then try again.";
  const sendOrCopy =
    "Monochrome session. OK sends it to dredge; copy it from here if you need it. To get a new session instead, clear the box and press OK.";
  const startOver = "Session cleared. Play a track, then click this bookmark again.";
  const bookmarklet = $derived(
    "javascript:(()=>{try{" +
      'const s=localStorage.getItem("playback-session");' +
      `if(!s){alert(${JSON.stringify(noSessionYet)});return}` +
      "const v=JSON.parse(s).session;" +
      `const a=prompt(${JSON.stringify(sendOrCopy)},v);` +
      "if(a===null)return;" +
      `if(a.trim()===""){localStorage.removeItem("playback-session");alert(${JSON.stringify(startOver)});location.reload();return}` +
      `location.href=${JSON.stringify(`${location.origin}${location.pathname}#/monochrome-session?s=`)}` +
      "+encodeURIComponent(v)" +
      '}catch(e){alert("dredge bookmarklet: "+e.message)}})()',
  );

  api.session().then(
    (s) => (status = s),
    (e) => onfail(e),
  );

  type Saved = "saved" | "refused" | "needs-key";

  async function save(session: string): Promise<Saved> {
    try {
      status = await api.saveSession(session);
      error = "";
      return "saved";
    } catch (e) {
      if (e instanceof Unauthorized) {
        onfail(e);
        return "needs-key";
      }
      error = (e as Error).message;
      return "refused";
    }
  }

  $effect(() => {
    if (!handoff) return;
    const session = handoff;
    untrack(() =>
      save(session).then((result) => {
        if (result !== "needs-key") onhandled();
      }),
    );
  });

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    await save(pasted);
    if (!error) {
      pasted = "";
      pasting = false;
    }
  }

  async function remove() {
    try {
      await api.clearSession();
      status = await api.session();
    } catch (e) {
      onfail(e);
    }
  }

  async function copy() {
    await navigator.clipboard.writeText(bookmarklet);
    note = "Bookmarklet copied. If your browser drops it when pasted into a bookmark, type javascript: by hand first.";
  }
</script>

{#if status}
  <section class="session">
    <p class:ok={status.state === "valid"} class:muted={status.state !== "valid"}>{summary}</p>
    <div class="actions">
      <Button onclick={() => (pasting = !pasting)}>Paste session</Button>
      <Button onclick={copy}>Copy bookmarklet</Button>
      {#if status.state !== "none"}<Button onclick={remove}>Remove</Button>{/if}
    </div>
    <p class="muted unselectable">
      Or drag
      <a
        class="drag"
        draggable="true"
        href={bookmarklet}
        onclick={(e) => e.preventDefault()}
        onselectstart={(e) => e.preventDefault()}>Send session to dredge</a
      >
      to your bookmarks bar.
    </p>
    {#if note}<p class="muted" role="status">{note}</p>{/if}
    {#if pasting}
      <form class="panel" onsubmit={submit}>
        <Field>
          <FieldLabel>Monochrome session</FieldLabel>
          <PasswordInput bind:value={pasted}>
            <PasswordInputControl required />
            <PasswordInputToggle aria-label="Show session" />
          </PasswordInput>
          <FieldDescription>
            From monochrome.st after playing a track: localStorage, playback-session. It lasts about 12 hours.
          </FieldDescription>
        </Field>
        <div class="actions"><Button type="submit" data-variant="solid">Save</Button></div>
      </form>
    {/if}
    {#if error}<p class="error">{error}</p>{/if}
  </section>
{/if}

<style>
  .session {
    margin-bottom: 1rem;
  }
  .drag {
    display: inline-block;
    padding: 0 0.5rem;
    border: 1px solid var(--ui-border);
    border-radius: var(--ui-radius);
    background: var(--surface);
    cursor: grab;
    text-decoration: none;
  }
  .unselectable {
    user-select: none;
    -webkit-user-select: none;
  }
</style>
