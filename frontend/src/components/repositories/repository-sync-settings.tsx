import { EyeIcon, EyeOffIcon } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import {
	Field,
	FieldContent,
	FieldDescription,
	FieldLabel,
	FieldTitle,
} from "@/components/ui/field";
import CopyButton from "@/components/copy-btn";
import { WebhookDocsLink } from "@/components/webhook-docs-link";
import { m } from "@/lib/paraglide/messages";
import { repositorySyncTypes, type RepositorySyncType } from "@/lib/repositories";

/** What is left to set up at the Git provider after the sync type was saved. */
export function RepositorySyncNextSteps({
	webhookUrl,
	webhookSecret,
}: {
	webhookUrl?: string;
	webhookSecret?: string;
}) {
	const [visible, setVisible] = useState(false);

	if (!webhookSecret) {
		return <p className="mt-4 text-sm text-muted-foreground">{m.repositoryNoFurtherAction()}</p>;
	}

	return (
		<div className="space-y-3 mt-4">
			<p className="text-sm text-muted-foreground">{m.repositoryWebhookSetupDescription()}</p>

			<div className="space-y-1">
				<p className="text-xs font-medium">{m.webhookUrl()}</p>
				<div className="flex items-center gap-1 rounded-md border bg-muted/50 px-3 py-1">
					<code className="flex-1 truncate font-mono text-sm">{webhookUrl}</code>
					<CopyButton text={webhookUrl ?? ""} title={m.copyWebhookUrl()} />
				</div>
			</div>

			<div className="space-y-1">
				<p className="text-xs font-medium">{m.webhookSecret()}</p>
				<div className="flex items-center gap-1 rounded-md border bg-muted/50 px-3 py-1">
					<code className="flex-1 truncate font-mono text-sm">
						{visible ? webhookSecret : "•".repeat(32)}
					</code>
					<Button
						type="button"
						variant="ghost"
						size="icon"
						className="h-7 w-7 shrink-0 text-muted-foreground hover:text-foreground"
						onClick={() => setVisible((v) => !v)}
						title={visible ? m.hideSecret() : m.revealSecret()}
					>
						{visible ? <EyeOffIcon className="h-4 w-4" /> : <EyeIcon className="h-4 w-4" />}
					</Button>
					<CopyButton text={webhookSecret} title={m.copyWebhookSecret()} />
				</div>
				<p className="text-xs text-muted-foreground">{m.saveSecretNow()}</p>
			</div>
			<WebhookDocsLink />
		</div>
	);
}

const syncTypeOptions: Record<
	RepositorySyncType,
	{ label: () => string; description: () => string }
> = {
	webhook: {
		label: () => m.syncTypeWebhookRecommended(),
		description: () => m.syncTypeWebhookDescription(),
	},
	polling: {
		label: () => m.syncTypePolling(),
		description: () => m.syncTypePollingDescription(),
	},
	manual: {
		label: () => m.syncTypeManual(),
		description: () => m.syncTypeManualDescription(),
	},
};

export function SyncTypeRadioGroup({
	value,
	onChange,
	onBlur,
	disabled,
}: {
	value: RepositorySyncType;
	onChange: (v: RepositorySyncType) => void;
	onBlur: () => void;
	disabled?: boolean;
}) {
	return (
		<RadioGroup
			value={value}
			onBlur={onBlur}
			onValueChange={(v: RepositorySyncType) => onChange(v)}
			disabled={disabled}
		>
			{repositorySyncTypes.map((syncType) => {
				const inputId = `syncType-${syncType}`;
				const { label, description } = syncTypeOptions[syncType];
				return (
					<FieldLabel htmlFor={inputId} key={syncType} className="cursor-pointer transition-colors">
						<Field orientation="horizontal">
							<FieldContent className="ps-1">
								<FieldTitle>{label()}</FieldTitle>
								<FieldDescription>{description()}</FieldDescription>
							</FieldContent>
							<RadioGroupItem value={syncType} id={inputId} />
						</Field>
					</FieldLabel>
				);
			})}
		</RadioGroup>
	);
}
