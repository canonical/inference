package providers

import (
	"sort"

	"github.com/canonical/inference/internal/storage"
)

// mergeSnapProviders returns one provider per snap, combining three sources:
//   - stored providers with a snap instance name: they set the provider name
//     the user picked at install time;
//   - connected providers: they override stored ones for the same snap
//     instance and add the connection state and base URL;
//   - catalog entries: they are matched by snap name, derived from the
//     instance name, and supply the engines.
//
// A catalog entry is listed as an available, not yet installed provider only
// when no instance of its snap exists and no installed provider already uses
// its name.
func mergeSnapProviders(catalog, connected []Provider, stored map[string]storage.Provider) []Provider {
	catalogBySnapName := make(map[string]Provider, len(catalog))
	for _, provider := range catalog {
		catalogBySnapName[provider.SnapInstanceName] = provider
	}

	byInstanceName := make(map[string]Provider, len(stored)+len(connected))
	storedNames := make([]string, 0, len(stored))
	for name := range stored {
		storedNames = append(storedNames, name)
	}
	sort.Strings(storedNames)
	for _, name := range storedNames {
		instanceName := stored[name].SnapInstanceName
		if instanceName == nil {
			continue
		}
		if _, exists := byInstanceName[*instanceName]; exists {
			continue
		}
		byInstanceName[*instanceName] = Provider{
			Name:             name,
			SnapInstanceName: *instanceName,
			Backend:          BackendSnap,
			State:            StateUnknown,
			Connection:       ConnectionNotConnected,
		}
	}
	for _, provider := range connected {
		byInstanceName[provider.SnapInstanceName] = provider
	}

	installedSnapNames := make(map[string]struct{}, len(byInstanceName))
	usedNames := make(map[string]struct{}, len(byInstanceName))
	result := make([]Provider, 0, len(catalog)+len(byInstanceName))
	for instanceName, provider := range byInstanceName {
		snapName := storage.SnapName(instanceName)
		installedSnapNames[snapName] = struct{}{}
		usedNames[provider.Name] = struct{}{}
		if entry, ok := catalogBySnapName[snapName]; ok {
			provider.Engines = entry.Engines
		}
		result = append(result, provider)
	}
	for _, provider := range catalog {
		_, installed := installedSnapNames[provider.SnapInstanceName]
		_, nameUsed := usedNames[provider.Name]
		if !installed && !nameUsed {
			result = append(result, provider)
		}
	}
	return result
}
