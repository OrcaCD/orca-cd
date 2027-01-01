import { useHotkey } from "@tanstack/react-hotkeys";
import { Moon, Sun } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Kbd } from "@/components/ui/kbd";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { useTheme } from "@/components/theme-provider";
import { m } from "@/lib/paraglide/messages";

const hotkey = "D";

// Reveals the new theme in a circle that grows from the corner of the button.
const circleReveal = `
	@supports (view-transition-name: root) {
		::view-transition-old(root) {
			animation: none;
		}
		::view-transition-new(root) {
			animation: circle-expand 0.4s ease-out;
			transform-origin: top right;
		}
		@keyframes circle-expand {
			from {
				clip-path: circle(0% at 100% 0%);
			}
			to {
				clip-path: circle(150% at 100% 0%);
			}
		}
	}
`;

function revealFromButton() {
	const style = document.createElement("style");
	style.textContent = circleReveal;
	document.head.appendChild(style);
	setTimeout(() => style.remove(), 3000);
}

export function ThemeToggle() {
	const { theme, toggleTheme } = useTheme();
	useHotkey(hotkey, toggleTheme, { ignoreInputs: true, preventDefault: true });

	const label = m.switchToTheme({ theme: theme === "light" ? m.themeDark() : m.themeLight() });
	return (
		<Tooltip>
			<TooltipTrigger
				render={
					<Button
						variant="ghost"
						size="icon"
						className="relative overflow-hidden text-muted-foreground transition-colors"
						aria-label={label}
						onClick={() => {
							revealFromButton();
							toggleTheme();
						}}
					>
						{theme === "light" ? <Sun /> : <Moon />}
					</Button>
				}
			/>
			<TooltipContent>
				{label}
				<Kbd>{hotkey}</Kbd>
			</TooltipContent>
		</Tooltip>
	);
}
