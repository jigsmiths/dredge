<script lang="ts">
  import { untrack } from "svelte";
  import { ago, api, Unauthorized, type SessionStatus } from "./api";
  import { Button } from "@ui-sdk/svelte/button";
  import { Dialog, DialogBackdrop, DialogClose, DialogContent, DialogTitle } from "@ui-sdk/svelte/dialog";
  import { Field, FieldDescription, FieldLabel } from "@ui-sdk/svelte/field";
  import { PasswordInput, PasswordInputControl, PasswordInputToggle } from "@ui-sdk/svelte/password-input";
  import CopyByHand from "./CopyByHand.svelte";

  let {
    status = $bindable(),
    open = $bindable(false),
    onfail,
    handoff = "",
    onhandled = () => {},
  }: {
    status: SessionStatus;
    open?: boolean;
    onfail: (e: unknown) => void;
    handoff?: string;
    onhandled?: () => void;
  } = $props();

  const bookmarkUsedKey = "dredge-bookmark-used";

  let pasted = $state("");
  let error = $state("");
  let note = $state("");
  let byHand = $state(false);
  let bookmarkUsed = $state(localStorage.getItem(bookmarkUsedKey) !== null);

  const noSessionYet = "No Monochrome session here yet. Play a track on monochrome.st, then try again.";
  const sendOrCopy =
    "Monochrome session. OK sends it to dredge; copy it from here if you need it. To get a new session instead, clear the box and press OK.";
  const startOver = "Session cleared. Play a track, then click this bookmark again.";
  const bookmarklet =
    "javascript:(()=>{try{" +
    'const s=localStorage.getItem("playback-session");' +
    `if(!s){alert(${JSON.stringify(noSessionYet)});return}` +
    "const v=JSON.parse(s).session;" +
    `const a=prompt(${JSON.stringify(sendOrCopy)},v);` +
    "if(a===null)return;" +
    `if(a.trim()===""){localStorage.removeItem("playback-session");alert(${JSON.stringify(startOver)});location.reload();return}` +
    `location.href=${JSON.stringify(`${location.origin}${location.pathname}#/monochrome-session?s=`)}` +
    "+encodeURIComponent(v)" +
    '}catch(e){alert("dredge bookmarklet: "+e.message)}})()';

  type Saved = "saved" | "refused" | "needs-key";

  async function save(session: string): Promise<Saved> {
    try {
      status = await api.saveSession(session);
      error = "";
      open = false;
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
        if (result === "needs-key") return;
        localStorage.setItem(bookmarkUsedKey, "yes");
        bookmarkUsed = true;
        onhandled();
      }),
    );
  });

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if ((await save(pasted)) === "saved") pasted = "";
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(bookmarklet);
      note = "Bookmark copied. If your browser drops part of it when pasted, type javascript: by hand first.";
      byHand = false;
    } catch {
      note = "Could not copy the bookmark. Drag it, or select its address below and copy it yourself.";
      byHand = true;
    }
  }
</script>

{#if status.state === "expired" || status.state === "rejected"}
  <div class="page">
    <div class="notice">
      <div>
        <p class="error">
          <strong
            >{status.state === "expired"
              ? `The Monochrome session expired ${ago(status.expires)}.`
              : "Monochrome refused the session."}</strong
          >
        </p>
        <p>New downloads come from Soulseek until you renew it.</p>
      </div>
      <Button data-variant="solid" onclick={() => (open = true)}>Renew session</Button>
    </div>
  </div>
{/if}
{#if error && !open}<div class="page"><p class="error refused" role="alert">{error}</p></div>{/if}

<Dialog bind:open>
  <DialogBackdrop />
  <DialogContent class="renew" initialFocus="content">
    <DialogTitle>Renew the Monochrome session</DialogTitle>
    <ol>
      <li>
        <h3>Play any track on Monochrome</h3>
        <p class="muted">Playing starts a new session, which lasts about 12 hours.</p>
        <a class="open" href="https://monochrome.st" target="_blank" rel="noopener noreferrer">Open monochrome.st</a>
      </li>
      <li>
        <h3>Click your dredge bookmark there</h3>
        <p class="muted">It is called Send session to dredge.</p>
      </li>
      <li>
        <h3>You land back here</h3>
        <p class="muted">dredge looks for the wanted tracks again. One browser is enough, because everyone shares the session.</p>
      </li>
    </ol>
    <details open={!bookmarkUsed}>
      <summary>Set up the bookmark in this browser</summary>
      <p>Drag this to your bookmarks bar. You do this once.</p>
      <div class="actions">
        <a
          class="drag"
          draggable="true"
          href={bookmarklet}
          onclick={(e) => e.preventDefault()}
          onselectstart={(e) => e.preventDefault()}>Send session to dredge</a
        >
        <Button onclick={copy}>Copy it instead</Button>
      </div>
      {#if note}<p class="muted" role="status">{note}</p>{/if}
      {#if byHand}<CopyByHand label="Bookmark address" text={bookmarklet} />{/if}
    </details>
    <details>
      <summary>Paste a session by hand</summary>
      <form onsubmit={submit}>
        <Field>
          <FieldLabel>Monochrome session</FieldLabel>
          <PasswordInput bind:value={pasted}>
            <PasswordInputControl required />
            <PasswordInputToggle aria-label="Show session" />
          </PasswordInput>
          <FieldDescription>From monochrome.st after playing a track: local storage, playback-session.</FieldDescription>
        </Field>
        <div class="actions"><Button type="submit" data-variant="solid">Save session</Button></div>
      </form>
    </details>
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <div class="actions"><DialogClose>Close</DialogClose></div>
  </DialogContent>
</Dialog>

<style>
  .notice {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem 1.25rem;
    margin-bottom: 1.1rem;
    padding: 0.8rem 1rem;
    border: 2px solid var(--ui-destructive);
    border-radius: var(--ui-radius);
    background: var(--ui-background);
  }
  .refused {
    padding-bottom: 1rem;
  }
  :global(.renew[data-slot="dialog-content"]) {
    width: min(48rem, calc(100% - 2rem));
  }
  ol {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 1.25rem;
    margin: 0;
    padding: 0;
    list-style: none;
    counter-reset: step;
  }
  li {
    display: grid;
    gap: 0.4rem;
    align-content: start;
    justify-items: start;
    counter-increment: step;
  }
  li::before {
    content: counter(step);
    font-size: 1.6rem;
    font-style: italic;
    line-height: 1;
    color: var(--ui-destructive);
  }
  .open {
    padding: 0.4rem 0.75rem;
    border-radius: var(--ui-radius);
    background: var(--ui-primary);
    color: var(--ui-primary-foreground);
    font-weight: 600;
    text-decoration: none;
  }
  details[open] {
    display: grid;
    gap: 0.6rem;
  }
  details[open] summary {
    margin-bottom: 0.4rem;
  }
  form {
    display: grid;
    gap: 0.8rem;
  }
  .drag {
    display: inline-flex;
    align-items: center;
    min-height: 2.25rem;
    padding: 0 0.8rem;
    border: 1.5px dashed var(--ui-foreground);
    border-radius: var(--ui-radius);
    font-weight: 600;
    cursor: grab;
    text-decoration: none;
    user-select: none;
    -webkit-user-select: none;
  }
  @media (max-width: 600px) {
    ol {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
