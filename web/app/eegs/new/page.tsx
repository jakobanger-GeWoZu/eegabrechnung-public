"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";
import { useSession } from "next-auth/react";
import Link from "next/link";
import NetzbetreiberSelect from "@/components/netzbetreiber-select";
import EdaPortalUebernahmeHinweis from "@/components/eda-portal-uebernahme-hinweis";

const GEMEINSCHAFT_ID_RE = /^AT[A-Z0-9]{31}$/;
type Typ = "EEG" | "GEA" | "BEG" | "P2P" | "EVA";

const TYP_INFO: Record<Typ, { prefix: string; label: string; multiNb: boolean }> = {
  EEG: { prefix: "RC", label: "Erneuerbare-Energie-Gemeinschaft", multiNb: false },
  GEA: { prefix: "GC", label: "Gemeinschaftliche Erzeugungsanlage", multiNb: false },
  BEG: { prefix: "CC", label: "Bürgerenergiegemeinschaft", multiNb: true },
  P2P: { prefix: "PP", label: "Peer-to-Peer", multiNb: true },
  EVA: { prefix: "SC", label: "Eigenversorgungsanlage", multiNb: true },
};

// Auswahl „Art der Gemeinschaft“. Eine EEG wird gleich beim Anlegen als lokal
// oder regional festgelegt; daraus ergibt sich der ECType (RC_L/RC_R), den der
// Netzbetreiber erwartet. Bei GEA/BEG/P2P/EVA folgt er aus dem Typ.
type Art = "EEG_L" | "EEG_R" | Exclude<Typ, "EEG">;

const ART_INFO: Record<Art, { typ: Typ; titel: string; label: string; shareType: "" | "RC_L" | "RC_R" }> = {
  EEG_L: { typ: "EEG", titel: "Lokale EEG", label: "Erneuerbare-Energie-Gemeinschaft, lokal (RC_L)", shareType: "RC_L" },
  EEG_R: { typ: "EEG", titel: "Regionale EEG", label: "Erneuerbare-Energie-Gemeinschaft, regional (RC_R)", shareType: "RC_R" },
  GEA: { typ: "GEA", titel: "GEA", label: TYP_INFO.GEA.label, shareType: "" },
  BEG: { typ: "BEG", titel: "BEG", label: TYP_INFO.BEG.label, shareType: "" },
  P2P: { typ: "P2P", titel: "P2P", label: TYP_INFO.P2P.label, shareType: "" },
  EVA: { typ: "EVA", titel: "EVA", label: TYP_INFO.EVA.label, shareType: "" },
};

function validateGemeinschaftId(v: string): string | null {
  if (!v) return null;
  if (!v.startsWith("AT")) return 'Muss mit "AT" beginnen.';
  if (v.length !== 33) return `Muss genau 33 Zeichen lang sein (aktuell: ${v.length}).`;
  if (!GEMEINSCHAFT_ID_RE.test(v)) return "Nur Großbuchstaben und Ziffern erlaubt (nach AT).";
  return null;
}

function validateMarktpartnerId(v: string, typ: string): string | null {
  if (!v) return null;
  const prefix = TYP_INFO[typ as Typ]?.prefix ?? "RC";
  const re = new RegExp(`^${prefix}\\d{6}$`);
  if (!v.startsWith(prefix)) return `Muss mit "${prefix}" beginnen (${typ}).`;
  if (v.length !== 8) return `Muss genau 8 Zeichen lang sein (aktuell: ${v.length}).`;
  if (!re.test(v)) return `Format: ${prefix} gefolgt von 6 Ziffern (z.B. ${prefix}105970).`;
  return null;
}

export default function NewEEGPage() {
  const router = useRouter();
  const { data: session } = useSession();

  const [formData, setFormData] = useState({
    name: "",
    // Vorauswahl wie bisher: regionale EEG. Lokal muss bewusst gewählt werden.
    art: "EEG_R" as Art | null,
    gemeinschaft_typ: "EEG" as Typ,
    gemeinschaft_id: "",
    eda_marktpartner_id: "",
    netzbetreiber: "",
    eda_netzbetreiber_id: "",
  });
  const [touched, setTouched] = useState({ gemeinschaft_id: false, eda_marktpartner_id: false });
  const [artTouched, setArtTouched] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const gemeinschaftIdError = validateGemeinschaftId(formData.gemeinschaft_id);
  const marktpartnerIdError = validateMarktpartnerId(formData.eda_marktpartner_id, formData.gemeinschaft_typ);
  const artError = formData.art ? null : "Bitte wählen Sie die Art der Gemeinschaft.";
  const isValid = !gemeinschaftIdError && !marktpartnerIdError && !artError;

  const marktpartnerPrefix = TYP_INFO[formData.gemeinschaft_typ].prefix;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setTouched({ gemeinschaft_id: true, eda_marktpartner_id: true });
    setArtTouched(true);
    if (!session?.accessToken || !isValid || !formData.art) return;

    setLoading(true);
    setError(null);

    try {
      const res = await fetch(`/api/eegs`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          name: formData.name,
          gemeinschaft_typ: formData.gemeinschaft_typ,
          eda_share_type: ART_INFO[formData.art].shareType,
          gemeinschaft_id: formData.gemeinschaft_id,
          eda_marktpartner_id: formData.eda_marktpartner_id,
          netzbetreiber: formData.netzbetreiber,
          eda_netzbetreiber_id: formData.eda_netzbetreiber_id,
        }),
      });

      if (!res.ok) {
        let msg = `HTTP ${res.status}`;
        try {
          const body = await res.json();
          msg = body.message || body.error || msg;
        } catch { /* ignore */ }
        throw new Error(msg);
      }

      const eeg = await res.json();
      router.push(`/eegs/${eeg.id}`);
    } catch (err: unknown) {
      const e = err as Error;
      setError(e.message || "Fehler beim Erstellen.");
    } finally {
      setLoading(false);
    }
  };

  function fieldClass(hasError: boolean) {
    return `w-full px-3 py-2 border rounded-lg text-slate-900 placeholder-slate-400 focus:outline-none focus:ring-2 focus:border-transparent ${
      hasError
        ? "border-red-400 focus:ring-red-400"
        : "border-slate-300 focus:ring-blue-500"
    }`;
  }

  return (
    <div className="p-8">
      <div className="mb-6">
        <Link
          href="/eegs"
          className="text-sm text-slate-500 hover:text-slate-700 flex items-center gap-1 mb-4"
        >
          <svg className="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor">
            <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M15 19l-7-7 7-7" />
          </svg>
          Zurück zur Übersicht
        </Link>
        <h1 className="text-2xl font-bold text-slate-900">Neue Gemeinschaft anlegen</h1>
        <p className="text-slate-500 mt-1">Geben Sie die Grunddaten der neuen EEG, GEA oder BEG ein.</p>
      </div>

      <div className="max-w-2xl">
        <EdaPortalUebernahmeHinweis />
        <div className="bg-white rounded-xl border border-slate-200 p-6">
          {error && (
            <div className="mb-6 p-4 bg-red-50 border border-red-200 rounded-lg text-red-700">
              <p className="font-medium">Fehler</p>
              <p className="text-sm mt-1">{error}</p>
            </div>
          )}

          <form onSubmit={handleSubmit} className="space-y-5">

            {/* Name */}
            <div>
              <label className="block text-sm font-medium text-slate-700 mb-1.5">
                Name der Gemeinschaft *
              </label>
              <input
                type="text"
                required
                value={formData.name}
                onChange={(e) => setFormData({ ...formData, name: e.target.value })}
                placeholder="z.B. Sonnenkraft Graz"
                className={fieldClass(false)}
              />
            </div>

            {/* Typ */}
            <div>
              <label className="block text-sm font-medium text-slate-700 mb-1.5">
                Art der Gemeinschaft *
              </label>
              <div className="grid grid-cols-2 sm:grid-cols-3 gap-3">
                {(Object.keys(ART_INFO) as Art[]).map((art) => (
                  <label
                    key={art}
                    className={`flex items-start gap-3 px-4 py-3 border rounded-lg cursor-pointer transition-colors ${
                      formData.art === art
                        ? "border-blue-500 bg-blue-50 text-blue-800"
                        : "border-slate-300 hover:bg-slate-50 text-slate-700"
                    }`}
                  >
                    <input
                      type="radio"
                      name="art"
                      value={art}
                      required
                      checked={formData.art === art}
                      onChange={() => setFormData({
                        ...formData,
                        art,
                        gemeinschaft_typ: ART_INFO[art].typ,
                        // Präfix der Marktpartner-ID hängt vom Typ ab; lokal ↔ regional behält sie.
                        eda_marktpartner_id: ART_INFO[art].typ === formData.gemeinschaft_typ ? formData.eda_marktpartner_id : "",
                      })}
                      className="accent-blue-600 mt-0.5 shrink-0"
                    />
                    <div>
                      <span className="block font-medium">{ART_INFO[art].titel}</span>
                      <span className="block text-xs text-slate-500 mt-0.5">
                        {ART_INFO[art].label}
                      </span>
                    </div>
                  </label>
                ))}
              </div>
              {artTouched && artError ? (
                <p className="mt-1.5 text-xs text-red-600">{artError}</p>
              ) : (
                <p className="mt-1.5 text-xs text-slate-400">
                  Lokal oder regional legt fest, wie die EEG beim Netzbetreiber geführt wird (ECType). Später nur
                  bewusst in den Einstellungen (Tab EDA) änderbar.
                </p>
              )}
            </div>

            {/* Gemeinschafts-ID */}
            <div>
              <label className="block text-sm font-medium text-slate-700 mb-1.5">
                Gemeinschafts-ID *
              </label>
              <input
                type="text"
                required
                value={formData.gemeinschaft_id}
                onChange={(e) => setFormData({ ...formData, gemeinschaft_id: e.target.value.toUpperCase() })}
                onBlur={() => setTouched((t) => ({ ...t, gemeinschaft_id: true }))}
                placeholder="z.B. AT00999900000MUSTERTAL00000000001"
                className={fieldClass(!!(touched.gemeinschaft_id && gemeinschaftIdError))}
              />
              {touched.gemeinschaft_id && gemeinschaftIdError ? (
                <p className="mt-1.5 text-xs text-red-600">{gemeinschaftIdError}</p>
              ) : (
                <p className="mt-1.5 text-xs text-slate-400">AT + 31 alphanumerische Zeichen, gesamt 33</p>
              )}
            </div>

            {/* Marktpartner-ID */}
            <div>
              <label className="block text-sm font-medium text-slate-700 mb-1.5">
                Marktpartner-ID (EC-Nummer) *
              </label>
              <input
                type="text"
                required
                value={formData.eda_marktpartner_id}
                onChange={(e) => setFormData({ ...formData, eda_marktpartner_id: e.target.value.toUpperCase() })}
                onBlur={() => setTouched((t) => ({ ...t, eda_marktpartner_id: true }))}
                placeholder={`z.B. ${marktpartnerPrefix}105970`}
                className={fieldClass(!!(touched.eda_marktpartner_id && marktpartnerIdError))}
              />
              {touched.eda_marktpartner_id && marktpartnerIdError ? (
                <p className="mt-1.5 text-xs text-red-600">{marktpartnerIdError}</p>
              ) : (
                <p className="mt-1.5 text-xs text-slate-400">{marktpartnerPrefix} + 6 Ziffern, gesamt 8 Zeichen</p>
              )}
            </div>

            {/* Netzbetreiber — nicht relevant für BEG/P2P/EVA (wird pro Zählpunkt aus dem ZP-Präfix abgeleitet) */}
            {!TYP_INFO[formData.gemeinschaft_typ].multiNb && (
              <div>
                <label className="block text-sm font-medium text-slate-700 mb-1.5">
                  Netzbetreiber *
                </label>
                <NetzbetreiberSelect
                  required
                  value={formData.netzbetreiber}
                  ecNummer={formData.eda_netzbetreiber_id}
                  onChange={(name, ecNummer) =>
                    setFormData({ ...formData, netzbetreiber: name, eda_netzbetreiber_id: ecNummer })
                  }
                />
                {formData.eda_netzbetreiber_id && (
                  <p className="mt-1.5 text-xs text-slate-400">
                    Netzbetreiber-ID: <span className="font-mono">{formData.eda_netzbetreiber_id}</span>
                  </p>
                )}
              </div>
            )}

            <div className="flex gap-3 pt-2">
              <button
                type="submit"
                disabled={loading || (touched.gemeinschaft_id && !!gemeinschaftIdError) || (touched.eda_marktpartner_id && !!marktpartnerIdError)}
                className="px-6 py-2.5 bg-blue-700 text-white font-medium rounded-lg hover:bg-blue-800 disabled:opacity-50 disabled:cursor-not-allowed transition-colors focus:outline-none focus:ring-2 focus:ring-blue-500 focus:ring-offset-2"
              >
                {loading ? (
                  <span className="flex items-center gap-2">
                    <svg className="animate-spin h-4 w-4" fill="none" viewBox="0 0 24 24">
                      <circle className="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4" />
                      <path className="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z" />
                    </svg>
                    Erstelle...
                  </span>
                ) : (
                  `${formData.art ? ART_INFO[formData.art].titel : "Gemeinschaft"} anlegen`
                )}
              </button>
              <Link
                href="/eegs"
                className="px-6 py-2.5 border border-slate-300 text-slate-700 font-medium rounded-lg hover:bg-slate-50 transition-colors"
              >
                Abbrechen
              </Link>
            </div>
          </form>
        </div>
      </div>
    </div>
  );
}
