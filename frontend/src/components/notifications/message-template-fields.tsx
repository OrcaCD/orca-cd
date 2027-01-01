import { Send } from "lucide-react";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { AccordionSection } from "@/components/accordion-section";
import { Field, FieldDescription, FieldError } from "@/components/ui/field";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import {
	maxMessageTemplateLength,
	messageTemplateExample,
	messageTemplatePlaceholders,
	type MessageTemplates,
	type NotificationResource,
	notificationResources,
} from "@/lib/notifications";
import { m } from "@/lib/paraglide/messages";

const messageTemplateSchema = z
	.string()
	.trim()
	.max(maxMessageTemplateLength, m.validationNotificationMessageTemplateTooLong());

export const messageTemplatesSchema = z.object({
	applications: messageTemplateSchema,
	agents: messageTemplateSchema,
	repositories: messageTemplateSchema,
});

export const emptyMessageTemplates: MessageTemplates = {
	applications: "",
	agents: "",
	repositories: "",
};

export function trimMessageTemplates(templates: MessageTemplates): MessageTemplates {
	return {
		applications: templates.applications.trim(),
		agents: templates.agents.trim(),
		repositories: templates.repositories.trim(),
	};
}

type FieldErrorList = Array<{ message?: string } | undefined>;

export function NotificationMessageTemplateFields({
	value,
	onChange,
	onBlur,
	errors = [],
	onTest,
	isTesting = false,
	resource,
}: {
	value: MessageTemplates;
	onChange: (value: MessageTemplates) => void;
	onBlur?: () => void;
	errors?: unknown[];
	onTest?: (resource: NotificationResource, messageTemplate: string) => void;
	isTesting?: boolean;
	resource: NotificationResource;
}) {
	const isInvalid = errors.length > 0;
	const hasTemplates = notificationResources.some((tab) => value[tab].trim() !== "");

	return (
		<AccordionSection
			title={m.notificationMessageTemplates()}
			hint={
				<>
					<span className="font-normal text-muted-foreground">{m.optional()}</span>
					{hasTemplates && <span className="size-1.5 rounded-full bg-primary" aria-hidden="true" />}
				</>
			}
			defaultOpen={hasTemplates}
			forceOpen={isInvalid}
		>
			<Field data-invalid={isInvalid}>
				<FieldDescription>{m.notificationMessageTemplateDescription()}</FieldDescription>
				<div className="grid gap-2">
					<MessageTemplateField
						key={resource}
						resource={resource}
						value={value[resource]}
						onChange={(template) => onChange({ ...value, [resource]: template })}
						onBlur={onBlur}
						isInvalid={isInvalid}
					/>
					{onTest && (
						<Button
							type="button"
							variant="outline"
							size="sm"
							className="justify-self-start"
							onClick={() => onTest(resource, value[resource].trim())}
							disabled={isTesting}
						>
							<Send className="h-4 w-4" />
							{m.notificationMessageTemplateTest()}
						</Button>
					)}
				</div>
				{isInvalid && <FieldError errors={errors as FieldErrorList} />}
				<FieldDescription className="space-y-1.5">
					<span className="block">
						{m.notificationMessageTemplateExample()}{" "}
						<code className="font-mono text-xs">{messageTemplateExample}</code>
					</span>
					<span className="block">{m.notificationMessageTemplateMentionsHint()}</span>
				</FieldDescription>
			</Field>
		</AccordionSection>
	);
}

function MessageTemplateField({
	resource,
	value,
	onChange,
	onBlur,
	isInvalid,
}: {
	resource: NotificationResource;
	value: string;
	onChange: (value: string) => void;
	onBlur?: () => void;
	isInvalid: boolean;
}) {
	const id = `message-template-${resource}`;

	return (
		<>
			<Label htmlFor={id} className="sr-only">
				{m.notificationMessageTemplate()}
			</Label>
			<Textarea
				id={id}
				value={value}
				onBlur={onBlur}
				onChange={(event) => onChange(event.target.value)}
				placeholder="{{.Message}}"
				aria-describedby={`${id}-placeholders`}
				aria-invalid={isInvalid}
				maxLength={maxMessageTemplateLength}
				className="min-h-20 font-mono text-sm"
				spellCheck={false}
			/>
			<p id={`${id}-placeholders`} className="text-xs text-muted-foreground">
				{m.notificationMessageTemplatePlaceholders()}{" "}
				{messageTemplatePlaceholders[resource].map((placeholder, index) => (
					<span key={placeholder}>
						{index > 0 && ", "}
						<code className="font-mono">{`{{.${placeholder}}}`}</code>
					</span>
				))}
			</p>
		</>
	);
}
