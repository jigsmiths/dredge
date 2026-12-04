<script lang="ts">
  import { apiKey } from "./api";
  import { Button } from "@ui-sdk/svelte/button";
  import { Field, FieldDescription, FieldLabel } from "@ui-sdk/svelte/field";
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

<form class="panel" onsubmit={save}>
  <Field>
    <FieldLabel>API key</FieldLabel>
    <PasswordInput bind:value={key}>
      <PasswordInputControl required />
      <PasswordInputToggle aria-label="Show API key" />
    </PasswordInput>
    <FieldDescription>Set with DREDGE_API_KEY on the server. It is kept in this browser.</FieldDescription>
  </Field>
  {#if rejected}<p class="error">That key was not accepted.</p>{/if}
  <div class="actions"><Button type="submit" data-variant="solid">Save</Button></div>
</form>
