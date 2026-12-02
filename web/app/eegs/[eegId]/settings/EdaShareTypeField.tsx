"use client";

import { useState } from "react";

// Auswahl lokale/regionale EEG (ECType RC_L/RC_R) im EDA-Tab. Der Wert geht an den
// Netzbetreiber, deshalb muss eine Änderung eigens bestätigt werden. Ohne
// gespeicherten Wert (ältere EEG) gilt wie bisher regional (RC_R).
export default function EdaShareTypeField({
  stored,
  inputClass,
  labelClass,
}: {
  stored: string;
  inputClass: string;
  labelClass: string;
}) {
  const current = stored || "RC_R";
  const [value, setValue] = useState(current);
  const changed = value !== current;

  return (
    <div>
      <label className={labelClass}>Art der EEG (ECType gegenüber dem Netzbetreiber) *</label>
      <select
        name="eda_share_type"
        required
        value={value}
        onChange={(e) => setValue(e.target.value)}
        className={inputClass}
      >
        <option value="RC_L">Lokale EEG (RC_L)</option>
        <option value="RC_R">Regionale EEG (RC_R)</option>
      </select>
      <p className="text-xs text-slate-400 mt-1">
        Wird beim Anlegen der Gemeinschaft festgelegt und an den Netzbetreiber gemeldet (ECType in der
        Teilnahmefaktor-Änderung, Standard für neue Mehrfachteilnahmen).
      </p>
      {changed && (
        <div className="mt-2 p-3 bg-red-50 border border-red-200 rounded-lg text-sm text-red-800">
          <p className="font-medium">Achtung: Sie ändern die Art der EEG.</p>
          <p className="mt-1">
            Ändern Sie das nur, wenn sich die Art der Gemeinschaft beim Netzbetreiber tatsächlich geändert hat. Die
            Änderung gilt ab sofort für alle künftigen Meldungen an den Netzbetreiber; bereits gesendete Meldungen
            und bestehende Mehrfachteilnahmen bleiben unverändert.
          </p>
          <label className="mt-2 flex items-start gap-2">
            <input type="checkbox" required className="mt-0.5 accent-red-600" />
            <span>
              Ich bestätige: Der Netzbetreiber führt die Gemeinschaft als{" "}
              {value === "RC_L" ? "lokale EEG (RC_L)" : "regionale EEG (RC_R)"}.
            </span>
          </label>
        </div>
      )}
    </div>
  );
}
