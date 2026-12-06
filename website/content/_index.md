---
title: kernelward
description: Read-only MCP server that gives LLM clients the runtime-security events of Cilium Tetragon.
---

{{< blocks/cover height="auto" >}}

<h1 class="display-1 mt-0 mt-md-5 pb-4"><img class="td-cover-logo" src="assets/logo-dark.svg" alt="" width="70" height="70">kernelward</h1>
<p class="lead mt-4">Read-only MCP server that gives LLM clients the runtime-security events of Cilium Tetragon.</p>
<a class="btn btn-lg btn-secondary me-3 mb-4" href="tutorials/first-run-on-kind/">Run it on kind <i class="fa-solid fa-arrow-right ms-2"></i></a>
<a class="btn btn-lg btn-outline-light me-3 mb-4" href="how-to/install/">Install</a>
<p class="small">kernelward is a community project. The Cilium and Tetragon projects neither maintain nor endorse it.</p>

{{< /blocks/cover >}}

{{% blocks/section color="light" type="row" %}}

{{% blocks/feature icon="fa-graduation-cap" title="Tutorials" url="tutorials/" %}}
A first run: kernelward and Tetragon on a local kind cluster, with an MCP client asking what happened.
{{% /blocks/feature %}}

{{% blocks/feature icon="fa-screwdriver-wrench" title="How-to guides" url="how-to/" %}}
Install the server, connect a client, deploy with Helm, Compose or systemd, and set up mTLS to Tetragon.
{{% /blocks/feature %}}

{{% blocks/feature icon="fa-book" title="Reference" url="reference/" %}}
The seven tools and their arguments, every configuration key, and the CLI.
{{% /blocks/feature %}}

{{% blocks/feature icon="fa-lightbulb" title="Explanation" url="explanation/" %}}
The architecture, the token budget behind every response, and what the security model protects.
{{% /blocks/feature %}}

{{% /blocks/section %}}
