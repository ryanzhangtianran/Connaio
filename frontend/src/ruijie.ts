export const ruijieMTUPlaceholder = "默认 1380";

export function ruijieMTUError(value?: string): string {
  const s = value?.trim();
  if (!s || (/^\d+$/.test(s) && Number(s) >= 68 && Number(s) <= 4096)) return "";
  return "MTU 须为 68 到 4096 之间的整数，留空使用默认值";
}
