import { useState } from "react";
import { RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogFooter,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog";
import { m } from "@/lib/paraglide/messages";
import { EnvValueField, envValueMessage } from "./env-value-field";

export function ReplaceEnvSecretDialog({
	envKey,
	disabled,
	onReplace,
}: {
	envKey: string;
	disabled: boolean;
	onReplace: (value: string) => void;
}) {
	const [open, setOpen] = useState(false);
	const [value, setValue] = useState("");
	const [submitted, setSubmitted] = useState(false);

	const valueMessage = envValueMessage(value, submitted);

	function handleOpenChange(nextOpen: boolean) {
		setOpen(nextOpen);
		if (!nextOpen) {
			setValue("");
			setSubmitted(false);
		}
	}

	function handleSubmit(e: React.SyntheticEvent) {
		e.preventDefault();
		setSubmitted(true);
		if (valueMessage || value === "") {
			return;
		}
		onReplace(value);
		handleOpenChange(false);
	}

	return (
		<>
			<Button variant="ghost" size="sm" disabled={disabled} onClick={() => setOpen(true)}>
				<RefreshCw />
				{m.envReplace()}
			</Button>
			<Dialog open={open} onOpenChange={handleOpenChange}>
				<DialogContent className="sm:max-w-lg">
					<form onSubmit={handleSubmit} className="flex flex-col gap-4">
						<DialogHeader>
							<DialogTitle>{m.envReplaceTitle()}</DialogTitle>
							<DialogDescription>{m.envReplaceDescription({ key: envKey })}</DialogDescription>
						</DialogHeader>

						<EnvValueField
							id="env-replace-value"
							value={value}
							onChange={setValue}
							message={valueMessage}
						/>

						<DialogFooter>
							<Button type="button" variant="outline" onClick={() => handleOpenChange(false)}>
								{m.cancel()}
							</Button>
							<Button type="submit">{m.envReplaceConfirm()}</Button>
						</DialogFooter>
					</form>
				</DialogContent>
			</Dialog>
		</>
	);
}
