import type { ConnectedApp, ConsentDetails } from '$lib/api/types';

/** An app asking to connect, for the consent page in mock mode. */
export const consentDetails: ConsentDetails = {
	client_id: '7c0f3f8e-5d0b-4d55-9a57-0d4b8f2f1a10',
	client_name: 'Claude',
	redirect_host: 'claude.ai',
	scopes: ['read', 'write']
};

/** The apps connected to the demo account. */
export const connectedApps: ConnectedApp[] = [
	{
		id: '3d8f1e9a-27c4-4b0e-8a1f-5b6c7d8e9f01',
		client_id: '7c0f3f8e-5d0b-4d55-9a57-0d4b8f2f1a10',
		client_name: 'Claude',
		scopes: ['read', 'write'],
		created_at: '2026-06-02T09:14:00Z',
		last_used_at: '2026-06-28T18:40:00Z'
	},
	{
		id: '9a1b2c3d-4e5f-4a6b-8c7d-0e1f2a3b4c5d',
		client_id: '1f2e3d4c-5b6a-4789-9abc-def012345678',
		client_name: 'MCP Inspector',
		scopes: ['read'],
		created_at: '2026-06-20T12:00:00Z',
		last_used_at: null
	}
];
