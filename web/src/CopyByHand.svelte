<script lang="ts">
  import { Field, FieldLabel } from "@ui-sdk/svelte/field";
  import { Input } from "@ui-sdk/svelte/input";

  let { label, text }: { label: string; text: string } = $props();
</script>

<div class="by-hand">
  <Field>
    <FieldLabel>{label}</FieldLabel>
    <Input readonly value={text} onfocus={(e: FocusEvent) => (e.currentTarget as HTMLInputElement).select()} />
  </Field>
</div>

<style>
  .by-hand {
    width: 100%;
    max-width: 32rem;
  }
</style>
