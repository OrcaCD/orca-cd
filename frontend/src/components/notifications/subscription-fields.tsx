import { z } from "zod";
import { AccordionSection } from "@/components/accordion-section";
import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import { Field, FieldDescription, FieldError } from "@/components/ui/field";
import { Item, ItemContent, ItemDescription, ItemTitle } from "@/components/ui/item";
import { Label } from "@/components/ui/label";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useAgents } from "@/lib/agents";
import { useApplications } from "@/lib/applications";
import {
	getNotificationResourceEvents,
	type NotificationEvent,
	notificationEvents,
	type NotificationResource,
	notificationResources,
	subscriptionKeys,
	type NotificationSubscription,
} from "@/lib/notifications";
import { m } from "@/lib/paraglide/messages";
import { useRepositories } from "@/lib/repositories";
import { SwitchRow } from "@/components/switch-row";
import { notificationEventLabels, notificationResourceConfigs } from "@/lib/notification-resources";
import { MultiCombobox } from "@/components/multi-combobox";

export const notificationSubscriptionSchema = z.object({
	events: z.array(z.enum(notificationEvents)).min(1, m.validationNotificationEventsRequired()),
	allApplications: z.boolean(),
	applicationIds: z.array(z.string()),
	allAgents: z.boolean(),
	agentIds: z.array(z.string()),
	allRepositories: z.boolean(),
	repositoryIds: z.array(z.string()),
});

interface ResourceOption {
	id: string;
	name: string;
	description?: string;
}

export function NotificationSubscriptionFields({
	value,
	onChange,
	errors,
	resource,
	onResourceChange,
}: {
	value: NotificationSubscription;
	onChange: (value: NotificationSubscription) => void;
	errors?: Array<{ message?: string } | undefined>;
	resource: NotificationResource;
	onResourceChange: (resource: NotificationResource) => void;
}) {
	const isInvalid = (errors?.length ?? 0) > 0;

	const { data: applications } = useApplications();
	const { data: agents } = useAgents();
	const { data: repositories } = useRepositories();

	const options: Record<NotificationResource, ResourceOption[] | undefined> = {
		applications: applications?.map((app) => ({
			id: app.id,
			name: app.name,
			description: `${app.repositoryName} / ${app.agentName}`,
		})),
		agents: agents?.map((agent) => ({ id: agent.id, name: agent.name })),
		repositories: repositories?.map((repo) => ({
			id: repo.id,
			name: repo.name,
			description: repo.url,
		})),
	};

	return (
		<Field data-invalid={isInvalid}>
			<Tabs
				value={resource}
				onValueChange={(next) => onResourceChange(next as NotificationResource)}
			>
				<TabsList className="w-full">
					{notificationResources.map((resource) => {
						const selected = getNotificationResourceEvents(resource).filter((event) =>
							value.events.includes(event),
						).length;
						return (
							<TabsTrigger key={resource} value={resource}>
								{notificationResourceConfigs[resource].title()}
								<Badge variant={selected > 0 ? "secondary" : "outline"}>{selected}</Badge>
							</TabsTrigger>
						);
					})}
				</TabsList>
				{notificationResources.map((resource) => (
					<TabsContent key={resource} value={resource} className="grid gap-1 pt-1">
						<ResourceSubscriptionFields
							resource={resource}
							isInvalid={isInvalid}
							value={value}
							onChange={onChange}
							options={options[resource]}
						/>
					</TabsContent>
				))}
			</Tabs>
			{isInvalid && <FieldError errors={errors} />}
		</Field>
	);
}

function ResourceSubscriptionFields({
	resource,
	isInvalid,
	value,
	onChange,
	options,
}: {
	resource: NotificationResource;
	isInvalid: boolean;
	value: NotificationSubscription;
	onChange: (value: NotificationSubscription) => void;
	options: ResourceOption[] | undefined;
}) {
	const config = notificationResourceConfigs[resource];
	const { all, ids } = subscriptionKeys[resource];

	const toggleEvent = (event: NotificationEvent, checked: boolean) => {
		// Keep the catalog order so the payload is stable regardless of click order.
		onChange({
			...value,
			events: notificationEvents.filter((e) => (e === event ? checked : value.events.includes(e))),
		});
	};

	return (
		<>
			<AccordionSection title={m.notificationEvents()} defaultOpen forceOpen={isInvalid}>
				<div className="grid gap-2">
					<FieldDescription>{m.notificationEventsDescription()}</FieldDescription>
					<div className="grid gap-3 rounded-md border p-3">
						{getNotificationResourceEvents(resource).map((event) => (
							<div key={event} className="flex items-center gap-2">
								<Checkbox
									id={`notification-event-${event}`}
									checked={value.events.includes(event)}
									onCheckedChange={(checked) => toggleEvent(event, checked === true)}
								/>
								<Label htmlFor={`notification-event-${event}`} className="font-normal">
									{notificationEventLabels[event]()}
								</Label>
							</div>
						))}
					</div>
				</div>
			</AccordionSection>

			<AccordionSection title={config.title()} defaultOpen>
				<div className="grid gap-3">
					<SwitchRow
						label={config.all()}
						description={config.allDescription()}
						checked={value[all]}
						onCheckedChange={(checked) => onChange({ ...value, [all]: checked })}
					/>

					{!value[all] && (
						<ResourceSelectField
							placeholder={config.select()}
							empty={config.empty()}
							value={value[ids]}
							onChange={(selected) => onChange({ ...value, [ids]: selected })}
							options={options}
						/>
					)}
				</div>
			</AccordionSection>
		</>
	);
}

function ResourceSelectField({
	placeholder,
	empty,
	value,
	onChange,
	options,
}: {
	placeholder: string;
	empty: string;
	value: string[];
	onChange: (ids: string[]) => void;
	options: ResourceOption[] | undefined;
}) {
	return (
		<MultiCombobox
			items={options}
			itemValue={(option) => option.id}
			renderItem={(option) => (
				<Item className="p-0">
					<ItemContent>
						<ItemTitle className="whitespace-nowrap">{option.name}</ItemTitle>
						{option.description && <ItemDescription>{option.description}</ItemDescription>}
					</ItemContent>
				</Item>
			)}
			renderChip={(id) => options?.find((option) => option.id === id)?.name ?? id}
			value={value}
			onChange={onChange}
			placeholder={placeholder}
			empty={empty}
		/>
	);
}
