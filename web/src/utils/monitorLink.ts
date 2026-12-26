/** Where an incident's monitor is shown. Journeys have no page of their own. */
export function monitorLink(incident: { soul_id: string; soul_type?: string }): string {
  return incident.soul_type === 'journey' ? '/journeys' : `/souls/${incident.soul_id}`
}
