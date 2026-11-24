import { create } from "zustand";
import type {
  CatalogRelease,
  Food,
  FoodSearchResult,
  NutrientKey,
} from "../types/food.types";

type ApiFoodItem = {
  id: string;
  code: string;
  name: string;
  category: string;
  foodState?: string | null;
  sourceReference?: string | null;
  ediblePortionPercent: number | null;
} & Record<NutrientKey, number | null>;

type ApiSearchResponse = {
  source: string;
  release: CatalogRelease;
  foods: FoodSearchResult[];
};

type ApiFoodDetailResponse = {
  source: string;
  release: CatalogRelease;
  food: ApiFoodItem;
};

type ApiBatchFoodsResponse = {
  source: string;
  release: CatalogRelease;
  foods: ApiFoodItem[];
};

const MAX_BATCH_CODES = 30;

const CATEGORY_EMOJI: Record<string, string> = {
  Serealia: "🍚",
  Umbi: "🥔",
  "Kacang-kacangan": "🫘",
  Sayuran: "🥬",
  "Buah-buahan": "🍌",
  "Daging & Unggas": "🍗",
  "Ikan & Seafood": "🐟",
  Telur: "🥚",
  Susu: "🥛",
  "Lemak & Minyak": "🫒",
  Gula: "🧂",
};

function emojiForCategory(category: string): string {
  return CATEGORY_EMOJI[category] ?? "🍽️";
}

function toFood(item: ApiFoodItem): Food {
  return {
    ...item,
    id: item.code,
    emoji: emojiForCategory(item.category),
  };
}

type FoodCatalogStore = {
  foodsById: Record<string, Food>;
  release: CatalogRelease | null;
  loading: boolean;
  error: string | null;
  searchFoods: (
    query: string,
    signal?: AbortSignal,
  ) => Promise<FoodSearchResult[]>;
  ensureFood: (code: string) => Promise<Food | null>;
  hydrateEntries: (codes: string[]) => Promise<void>;
};

const inFlightDetails = new Map<string, Promise<Food | null>>();
let pendingHydrations = 0;

export const useFoodCatalog = create<FoodCatalogStore>((set, get) => ({
  foodsById: {},
  release: null,
  loading: false,
  error: null,

  searchFoods: async (query: string, signal?: AbortSignal) => {
    const trimmed = query.trim();
    if (!trimmed) {
      return [];
    }
    const res = await fetch(`/api/foods?q=${encodeURIComponent(trimmed)}`, {
      headers: { Accept: "application/json" },
      signal,
    });
    if (!res.ok) {
      throw new Error(`Search API returned HTTP ${res.status}`);
    }
    const payload = (await res.json()) as ApiSearchResponse;
    if (payload.release) {
      set({ release: payload.release });
    }
    return payload.foods ?? [];
  },

  ensureFood: async (code: string) => {
    const normalized = code.trim();
    if (!normalized) {
      return null;
    }
    const cached = get().foodsById[normalized];
    if (cached) {
      return cached;
    }
    const existing = inFlightDetails.get(normalized);
    if (existing) {
      return existing;
    }

    const req = (async (): Promise<Food | null> => {
      try {
        const res = await fetch(`/api/foods/${encodeURIComponent(normalized)}`, {
          headers: { Accept: "application/json" },
        });
        if (res.status === 404) {
          return null;
        }
        if (!res.ok) {
          throw new Error(`Food detail API returned HTTP ${res.status}`);
        }
        const payload = (await res.json()) as ApiFoodDetailResponse;
        const food = toFood(payload.food);
        set((state) => ({
          foodsById: { ...state.foodsById, [food.id]: food },
          release: payload.release ?? state.release,
          error: null,
        }));
        return food;
      } catch (err) {
        set({
          error:
            err instanceof Error
              ? err.message
              : "Gagal memuat detail gizi bahan dari API.",
        });
        return null;
      } finally {
        inFlightDetails.delete(normalized);
      }
    })();

    inFlightDetails.set(normalized, req);
    return req;
  },

  hydrateEntries: async (codes: string[]) => {
    const uniqueMissing = [
      ...new Set(codes.map((c) => c.trim()).filter(Boolean)),
    ].filter((code) => !get().foodsById[code]);

    if (!uniqueMissing.length) {
      return;
    }

    pendingHydrations++;
    set({ loading: true, error: null });
    try {
      const waitExisting: Promise<Food | null>[] = [];
      const toFetch: string[] = [];

      for (const code of uniqueMissing) {
        const existing = inFlightDetails.get(code);
        if (existing) {
          waitExisting.push(existing);
        } else {
          toFetch.push(code);
        }
      }

      const batchPromises: Promise<void>[] = [];
      for (let i = 0; i < toFetch.length; i += MAX_BATCH_CODES) {
        const chunk = toFetch.slice(i, i + MAX_BATCH_CODES);
        const batchReq = (async (): Promise<Record<string, Food>> => {
          try {
            const res = await fetch(
              `/api/foods/batch?codes=${encodeURIComponent(chunk.join(","))}`,
              { headers: { Accept: "application/json" } },
            );
            if (!res.ok) {
              throw new Error(`Food batch API returned HTTP ${res.status}`);
            }
            const payload = (await res.json()) as ApiBatchFoodsResponse;
            const fetchedMap: Record<string, Food> = {};
            for (const item of payload.foods ?? []) {
              const food = toFood(item);
              fetchedMap[food.id] = food;
            }
            set((state) => ({
              foodsById: { ...state.foodsById, ...fetchedMap },
              release: payload.release ?? state.release,
              error: null,
            }));
            return fetchedMap;
          } catch (err) {
            set({
              error:
                err instanceof Error
                  ? err.message
                  : "Gagal memuat detail gizi bahan dari API.",
            });
            return {};
          } finally {
            for (const code of chunk) {
              inFlightDetails.delete(code);
            }
          }
        })();

        for (const code of chunk) {
          inFlightDetails.set(
            code,
            batchReq.then((map) => map[code] ?? null),
          );
        }
        batchPromises.push(batchReq.then(() => undefined));
      }

      await Promise.all([...waitExisting, ...batchPromises]);
    } finally {
      pendingHydrations = Math.max(0, pendingHydrations - 1);
      if (pendingHydrations === 0) {
        set({ loading: false });
      }
    }
  },
}));
