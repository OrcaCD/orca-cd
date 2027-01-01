import { z } from "zod";
import { m } from "@/lib/paraglide/messages";

export const authTokenSchema = z.string().trim().max(1024, m.validationAuthTokenMaxLength());

export const pollingIntervalLimits = { min: 60, max: 24 * 60 * 60 }; // seconds
export const defaultPollingIntervalSeconds = 300;

export const pollingIntervalSchema = z
	.number()
	.min(
		pollingIntervalLimits.min,
		m.validationPollingIntervalMin({ min: pollingIntervalLimits.min }),
	)
	.max(
		pollingIntervalLimits.max,
		m.validationPollingIntervalMax({ max: pollingIntervalLimits.max }),
	);
