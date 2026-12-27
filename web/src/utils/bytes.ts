/** "480 MB", "1.5 GB": units of 1024, as memory limits are written. */
export function formatBytes(bytes: number): string {
  const mb = bytes / 1024 ** 2
  return mb < 1024 ? `${Math.round(mb)} MB` : `${Number((mb / 1024).toFixed(1))} GB`
}
