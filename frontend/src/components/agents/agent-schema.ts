import { z } from "zod";
import { isIpOrCidr, parseIpList } from "@/lib/ip";
import { m } from "@/lib/paraglide/messages";

const maxAllowedIps = 50;

export const agentSchema = z.object({
	name: z
		.string()
		.trim()
		.min(1, m.validationAgentNameRequired())
		.max(128, m.validationAgentNameMaxLength()),
	icon: z.string(),
	allowedIps: z.string().superRefine((value, ctx) => {
		const entries = parseIpList(value);
		if (entries.length > maxAllowedIps) {
			ctx.addIssue({ code: "custom", message: m.validationAgentAllowedIpsMaxCount() });
		}
		const invalid = entries.find((entry) => !isIpOrCidr(entry));
		if (invalid !== undefined) {
			ctx.addIssue({
				code: "custom",
				message: m.validationAgentAllowedIpInvalid({ value: invalid }),
			});
		}
	}),
});
