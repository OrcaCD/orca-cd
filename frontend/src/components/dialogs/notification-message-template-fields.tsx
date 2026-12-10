import { Send } from "lucide-react";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Field, FieldDescription, FieldError } from "@/components/ui/field";
import { Label } from "@/components/ui/label";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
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
import { resourceConfigs } from "./notification-subscription-fields";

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
	onResourceChange,
}: {
	value: MessageTemplates;
	onChange: (value: MessageTemplates) => void;
	onBlur?: () => void;
	errors?: unknown[];
	onTest?: (resource: NotificationResource, messageTemplate: string) => void;
	isTesting?: boolean;
	resource: NotificationResource;
	onResourceChange: (resource: NotificationResource) => void;
}) {
	const isInvalid = errors.length > 0;

	return (
		<Field data-invalid={isInvalid}>
			<Label>
				{m.notificationMessageTemplates()} {m.optional()}
			</Label>
			<FieldDescription>{m.notificationMessageTemplateDescription()}</FieldDescription>
			<Tabs
				value={resource}
				onValueChange={(next) => onResourceChange(next as NotificationResource)}
			>
				<TabsList className="w-full">
					{notificationResources.map((tab) => (
						<TabsTrigger key={tab} value={tab}>
							{resourceConfigs[tab].title()}
							{value[tab].trim() && (
								<span className="size-1.5 rounded-full bg-primary" aria-hidden="true" />
							)}
						</TabsTrigger>
					))}
				</TabsList>
				{notificationResources.map((tab) => (
					<TabsContent key={tab} value={tab} className="grid gap-2 pt-1">
						<MessageTemplateField
							resource={tab}
							value={value[tab]}
							onChange={(template) => onChange({ ...value, [tab]: template })}
							onBlur={onBlur}
							isInvalid={isInvalid}
						/>
						{onTest && (
							<Button
								type="button"
								variant="outline"
								size="sm"
								className="justify-self-start"
								onClick={() => onTest(tab, value[tab].trim())}
								disabled={isTesting}
							>
								<Send className="h-4 w-4" />
								{m.notificationMessageTemplateTest()}
							</Button>
						)}
					</TabsContent>
				))}
			</Tabs>
			{isInvalid && <FieldError errors={errors as FieldErrorList} />}
			<FieldDescription className="space-y-1.5">
				<span className="block">
					{m.notificationMessageTemplateExample()}{" "}
					<code className="font-mono text-xs">{messageTemplateExample}</code>
				</span>
				<span className="block">{m.notificationMessageTemplateMentionsHint()}</span>
			</FieldDescription>
		</Field>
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
