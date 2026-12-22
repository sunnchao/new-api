import { handleApiEndpointDisabled } from '../utils/proxy.js';

export async function onRequest(context) {
  return handleApiEndpointDisabled(context);
}
