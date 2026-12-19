export const getPlatformName = (platformCode: string): string => {
    const platformMap: Record<string, string> = {
        "XUEXITONG": "学习通"
    }
    return platformMap[platformCode] || platformCode
}
