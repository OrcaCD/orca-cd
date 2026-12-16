import { X } from "lucide-react";
import { useState } from "react";
import z from "zod";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ButtonGroup } from "@/components/ui/button-group";
import { FieldError } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { m } from "@/lib/paraglide/messages";

// A registry host with an optional port, without a path.
const registrySchema = z
	.string()
	.trim()
	.toLowerCase()
	.regex(/^[a-z0-9.-]+(:\d+)?$/, m.validationRegistryHost());

// RegistryListInput edits a list of registry hosts like registry.example.com:5000.
export function RegistryListInput({
	id,
	value,
	onChange,
	disabled,
}: {
	id: string;
	value: string[];
	onChange: (registries: string[]) => void;
	disabled?: boolean;
}) {
	const [newRegistry, setNewRegistry] = useState("");
	const [error, setError] = useState<string | null>(null);

	function addRegistry() {
		const parsed = registrySchema.safeParse(newRegistry);
		if (!parsed.success) {
			setError(parsed.error.issues[0]?.message ?? m.validationRegistryHost());
			return;
		}
		if (!value.includes(parsed.data)) {
			onChange([...value, parsed.data]);
		}
		setNewRegistry("");
		setError(null);
	}

	return (
		<div className="space-y-2">
			{value.length > 0 && (
				<div className="flex flex-wrap gap-2">
					{value.map((registry) => (
						<Badge key={registry} variant="secondary" className="gap-1 pr-0.5 font-mono">
							{registry}
							{!disabled && (
								<Button
									type="button"
									variant="ghost"
									size="icon-xs"
									className="size-4 rounded-sm"
									aria-label={m.releaseAgeRemoveRegistry({ registry })}
									onClick={() => onChange(value.filter((r) => r !== registry))}
								>
									<X />
								</Button>
							)}
						</Badge>
					))}
				</div>
			)}
			<ButtonGroup className="w-full">
				<Input
					id={id}
					placeholder="registry.example.com:5000"
					value={newRegistry}
					disabled={disabled}
					aria-invalid={error !== null}
					onChange={(e) => {
						setNewRegistry(e.target.value);
						setError(null);
					}}
					onKeyDown={(e) => {
						if (e.key === "Enter") {
							e.preventDefault();
							addRegistry();
						}
					}}
				/>
				<Button type="button" variant="outline" onClick={addRegistry} disabled={disabled}>
					{m.releaseAgeAddRegistry()}
				</Button>
			</ButtonGroup>
			{error && <FieldError errors={[{ message: error }]} />}
		</div>
	);
}
