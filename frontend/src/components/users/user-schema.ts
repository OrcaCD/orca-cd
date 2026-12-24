import { z } from "zod";
import { m } from "@/lib/paraglide/messages";

export const userProfileSchema = z.object({
	name: z.string().trim().min(3, m.validationNameMinLength()).max(64, m.validationNameMaxLength()),
	email: z.email(m.validationMustBeValidEmailAddress()).trim(),
});
