import type { Collection, CollectionInput, ProductCollection } from './types'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'

function base(): string {
  return `${appEnv().VITE_API_BASE_URL}/collections`
}

// The collections a product is in sit under the product, like its other reads.
function productCollectionsURL(productId: string): string {
  return `${appEnv().VITE_API_BASE_URL}/pms/products/${encodeURIComponent(productId)}/collections`
}

interface Envelope<T> {
  data: T | null
  total?: number
  error: { code?: string; message?: string } | null
}

async function request<T>(path: string, options: RequestInit, token: string): Promise<Envelope<T>> {
  return send<T>(`${base()}${path}`, options, token)
}

async function send<T>(url: string, options: RequestInit, token: string): Promise<Envelope<T>> {
  const res = await fetch(url, {
    ...options,
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}`, ...options.headers },
  })
  const body: Envelope<T> = await res.json()
  if (!res.ok || body.error) throw CodedApiError.fromEnvelope(body.error, res.status)
  return body
}

export async function listCollections(token: string, page = 1, perPage = 100): Promise<{ items: Collection[]; total: number }> {
  const body = await request<Collection[]>(`?page=${page}&per_page=${perPage}`, { method: 'GET' }, token)
  return { items: body.data ?? [], total: body.total ?? 0 }
}

export async function getCollection(token: string, id: string): Promise<Collection> {
  return (await request<Collection>(`/${id}`, { method: 'GET' }, token)).data!
}

// createCollection creates a collection; a manual one with its products,
// in order, in the same call (#231).
export async function createCollection(token: string, input: CollectionInput, productIds?: string[]): Promise<Collection> {
  const body = productIds ? { ...input, product_ids: productIds } : input
  return (await request<Collection>('', { method: 'POST', body: JSON.stringify(body) }, token)).data!
}

// updateCollection saves a collection's settings; a manual one's products
// too, in order, in the same call (#243). Without productIds the products
// stay as they are (product_ids null: a PUT sends every property).
export async function updateCollection(token: string, id: string, input: CollectionInput, productIds?: string[]): Promise<Collection> {
  const body = { ...input, product_ids: productIds ?? null }
  return (await request<Collection>(`/${id}`, { method: 'PUT', body: JSON.stringify(body) }, token)).data!
}

export async function deleteCollection(token: string, id: string): Promise<void> {
  await request<null>(`/${id}`, { method: 'DELETE' }, token)
}

// setCollectionProducts replaces only a manual collection's products (its
// own rule). The editor saves products with updateCollection instead.
export async function setCollectionProducts(token: string, id: string, productIds: string[]): Promise<Collection> {
  return (await request<Collection>(`/${id}/products`, { method: 'PUT', body: JSON.stringify({ product_ids: productIds }) }, token)).data!
}

// listProductCollections lists the collections a product is in: the manual
// ones that picked it and the smart ones whose conditions it matches.
export async function listProductCollections(token: string, productId: string): Promise<ProductCollection[]> {
  return (await send<ProductCollection[]>(productCollectionsURL(productId), { method: 'GET' }, token)).data ?? []
}
