<script lang="ts">
  import { Progress, ProgressIndicator, ProgressLabel, ProgressTrack } from "@ui-sdk/svelte/progress";

  let { label }: { label: string } = $props();
</script>

<Progress value={null} class="loading">
  <ProgressLabel>{label}</ProgressLabel>
  <ProgressTrack>
    <ProgressIndicator />
  </ProgressTrack>
</Progress>
