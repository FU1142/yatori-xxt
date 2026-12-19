import axios from 'axios'
import type { Account } from '@/components/account-list'

const apiClient = axios.create({
  baseURL: 'http://localhost:8080/api',
  timeout: 10000,
  headers: {
    'Content-Type': 'application/json',
  },
})

apiClient.interceptors.request.use(
  (config) => config,
  (error) => Promise.reject(error),
)

apiClient.interceptors.response.use(
  (response) => response.data,
  (error) => {
    console.error('API请求错误:', error)
    return Promise.reject(error)
  },
)

export interface AddAccountParams {
  accountType: string
  account: string
  password: string
}

export interface AddAccountResponse {
  code: number
  message: string
  data?: Account
}

export const addAccount = async (params: AddAccountParams): Promise<AddAccountResponse> => {
  try {
    return (await apiClient.post('/v1/addAccount', params)) as AddAccountResponse
  } catch (error: any) {
    return {
      code: 500,
      message: error.response?.data?.message || '添加账号失败',
    }
  }
}

export interface GetAccountsResponse {
  code: number
  message: string
  data: {
    users: Array<{
      uid: string
      accountType: string
      account: string
      password: string
      isRunning: boolean
      userConfigJson: string
    }>
    total: number
  }
}

export const getAccounts = async (): Promise<GetAccountsResponse> => {
  try {
    return (await apiClient.get('/v1/accountList')) as GetAccountsResponse
  } catch (error: any) {
    console.error('Error in getAccounts:', error)
    return {
      code: 500,
      message: error.response?.data?.message || '获取账号列表失败',
      data: { users: [], total: 0 },
    }
  }
}

export interface DeleteAccountsResponse {
  code: number
  message: string
}

export const deleteAccountForUid = async (uid: string): Promise<DeleteAccountsResponse> => {
  try {
    return (await apiClient.post('/v1/deleteAccount', { uid })) as DeleteAccountsResponse
  } catch (error: any) {
    console.error('Error in deleteAccount:', error)
    return {
      code: 500,
      message: error.response?.data?.message || '删除账号失败',
    }
  }
}

export interface StartBrushForUidResponse {
  code: number
  message: string
}

export const startBrushForUid = async (uid: string): Promise<StartBrushForUidResponse> => {
  try {
    return (await apiClient.post(`/v1/startBrush/${uid}`)) as StartBrushForUidResponse
  } catch (error: any) {
    console.error('Error in startBrush:', error)
    return {
      code: 500,
      message: error.response?.data?.message || '启动刷课失败',
    }
  }
}

export interface StopBrushForUidResponse {
  code: number
  message: string
}

export const stopBrushForUid = async (uid: string): Promise<StopBrushForUidResponse> => {
  try {
    return (await apiClient.post(`/v1/stopBrush/${uid}`)) as StopBrushForUidResponse
  } catch (error: any) {
    console.error('Error in stopBrush:', error)
    return {
      code: 500,
      message: error.response?.data?.message || '停止刷课失败',
    }
  }
}

export interface CourseListResponse {
  code: number
  message: string
  data?: any
}

export const getCourseList = async (uid: string): Promise<CourseListResponse> => {
  try {
    return (await apiClient.get(`/v1/getAccountCourseList/${uid}`)) as CourseListResponse
  } catch (error: any) {
    console.error('Error in getCourseList:', error)
    return {
      code: 500,
      message: error.response?.data?.message || '获取课程列表失败',
    }
  }
}

export default apiClient
