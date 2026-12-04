package eda

import (
	"time"

	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/domain"
	edaxml "github.com/lutzerb/eegabrechnung/internal/eda/xml"
)

// ReadingsFromCRMsg macht die Zuordnung OBIS-Code → wh_total/wh_community/wh_self des
// Workers für andere Wege nutzbar, über die dieselben DATEN_CRMSG ankommen (EDA-Portal-
// Abruf, internal/edaportal). So gilt überall dieselbe Zuordnung wie beim EDA-Mail-Import.
func ReadingsFromCRMsg(resolve func(ts time.Time) (uuid.UUID, bool), record *edaxml.CRMsgRecord, transitionAt time.Time) []domain.EnergyReading {
	return buildReadingsFromCRMsg(resolve, record, transitionAt)
}

// SchemaDirection liefert die Energierichtung, die die OBIS-Codes einer Nachricht
// nahelegen ("CONSUMPTION", "GENERATION" oder "" = kein eindeutiges Signal).
func SchemaDirection(record *edaxml.CRMsgRecord) string {
	return detectSchemaDirection(record)
}
