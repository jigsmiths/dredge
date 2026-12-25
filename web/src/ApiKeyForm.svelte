<script lang="ts">
  import { apiKey } from "./api";
  import { Button } from "@ui-sdk/svelte/button";
  import { Field, FieldLabel } from "@ui-sdk/svelte/field";
  import { PasswordInput, PasswordInputControl, PasswordInputToggle } from "@ui-sdk/svelte/password-input";

  let { rejected = false, onsave }: { rejected?: boolean; onsave: () => void } = $props();

  let key = $state("");

  function save(e: SubmitEvent) {
    e.preventDefault();
    apiKey.set(key.trim());
    key = "";
    onsave();
  }
</script>

<main class="lock">
  <form onsubmit={save}>
    <p class="wordmark">dredge</p>
    <h1>Unlock dredge in this browser</h1>
    <!-- Password managers only save a key that has a username beside it. -->
    <input class="username" name="username" autocomplete="username" value="dredge" readonly tabindex="-1" aria-hidden="true" />
    <Field>
      <FieldLabel>API key</FieldLabel>
      <PasswordInput bind:value={key} autoComplete="current-password">
        <PasswordInputControl name="password" required />
        <PasswordInputToggle aria-label="Show API key" />
      </PasswordInput>
    </Field>
    {#if rejected}<p class="error" role="alert">That key was not accepted.</p>{/if}
    <Button type="submit" data-variant="solid">Unlock</Button>
    <p>Already unlocked on another device? Open Settings there, choose Add a device and scan the code.</p>
    <p class="muted">
      Let your password manager save the key, and it can fill it in on your other browsers. The key is DREDGE_API_KEY on
      the server.
    </p>
  </form>
</main>

<style>
  .lock {
    display: grid;
    align-content: center;
    min-height: 100dvh;
    padding: 2.5rem 1.25rem;
    background: var(--water);
  }
  form {
    position: relative;
    display: grid;
    gap: 1.1rem;
    width: 100%;
    max-width: 27rem;
    margin-inline: auto;
  }
  .muted {
    color: inherit;
  }
  .username {
    position: absolute;
    width: 1px;
    height: 1px;
    padding: 0;
    border: 0;
    clip-path: inset(50%);
  }
</style>
