import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

const platformMap: Record<string, string> = {
  XUEXITONG: '学习通',
}

export function getPlatformName(platformCode: string): string {
  return platformMap[platformCode] || platformCode
}
