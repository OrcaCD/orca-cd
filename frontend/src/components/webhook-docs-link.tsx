import { DocsLink } from "@/components/docs-link";
import { m } from "@/lib/paraglide/messages";

export function WebhookDocsLink() {
	return (
		<DocsLink href="https://orcacd.dev/docs/configuration/webhooks">{m.webhookDocsLink()}</DocsLink>
	);
}
