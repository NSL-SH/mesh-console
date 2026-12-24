<script lang="ts">
  import ChannelsCard from '../lib/ChannelsCard.svelte'
  import MailForwardCard from '../lib/MailForwardCard.svelte'
  import Email from './Email.svelte'
</script>

<ChannelsCard />
<h2>Email from your apps</h2>
<Email />
<h2>Your email address</h2>
<MailForwardCard />

<style>
  h2 {
    margin: 1.75rem 0 0.9rem;
    font-size: 1.05rem;
  }
</style>
