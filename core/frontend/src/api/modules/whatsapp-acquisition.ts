import { instance } from '@/api'
import type {
	AcquisitionPage,
	AcquisitionRun,
	AcquisitionStart,
	TransferRequest,
	TransferResult,
} from '@/types/whatsapp-acquisition'
const base = '/okwhip/v1/whatsapp/acquisition'
export const startWhatsAppAcquisition = (input: AcquisitionStart) =>
	instance.post<AcquisitionPage, AcquisitionPage>(`${base}/start`, input)
export const getWhatsAppAcquisition = (run_id: string) =>
	instance.post<AcquisitionRun, AcquisitionRun>(`${base}/get`, { run_id })
export const whatsAppAcquisitionResults = (input: {
	run_id: string
	cursor: string
	limit: number
}) => instance.post<AcquisitionPage, AcquisitionPage>(`${base}/results`, input)
export const transferWhatsAppContact = (input: TransferRequest) =>
	instance.post<TransferResult, TransferResult>(`${base}/transfer`, input)
