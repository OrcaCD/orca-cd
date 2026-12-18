export function mockControl(name: string, baseUrl: string) {
	return async function control(path: string, method: string, body?: unknown) {
		const response = await fetch(`${baseUrl}/${path}`, {
			method,
			headers: { "Content-Type": "application/json" },
			body: body === undefined ? undefined : JSON.stringify(body),
		});
		if (!response.ok) {
			throw new Error(`${name} mock ${method} ${path} failed: ${response.status}`);
		}
		return response;
	};
}
