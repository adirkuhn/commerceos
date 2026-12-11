package shipping

// ResolvedOptions is the outcome of layering a carrier-specific override
// over a connection's global defaults over this package's own hardcoded
// fallback -- see ResolveOptions.
type ResolvedOptions struct {
	Carrier           Carrier
	PackageType       PackageType
	LabelFormat       string
	SignatureRequired bool
	OnlyRecipient     bool
	// Insure is the resolved on/off decision only -- this package is a pure
	// function with no I/O, so it can't know the SalesOrder's value to
	// compute an actual amount. CreateShipmentUseCase looks up that value
	// and computes the insured amount itself when this is true.
	Insure bool
}

// LabelOptions are the choices made for one label; nil/empty keeps the
// carrier's or connection's own default.
type LabelOptions struct {
	PackageType       *PackageType
	LabelFormat       string
	SignatureRequired *bool
	OnlyRecipient     *bool
	Insure            *bool
}

// ResolveOptions layers, in priority order: the choices for this one label,
// then a ShippingCarrierOverride field (if non-nil), then the connection's
// ShippingConnectionSettings (if a settings row exists), then this
// package's own hardcoded default -- pure function, no I/O, so
// CreateShipmentUseCase can unit test the layering without a real
// repository. settings/override may both be nil (a connection with no
// configuration at all yet, and/or no override for this specific carrier).
//
// What insurance forces and what the package type forbids is worked out
// last, on the final choices, so it follows a choice made for one label too.
func ResolveOptions(settings *ShippingConnectionSettings, override *ShippingCarrierOverride, carrier Carrier, label LabelOptions) ResolvedOptions {
	out := ResolvedOptions{
		Carrier:     carrier,
		PackageType: PackageTypePackage,
		LabelFormat: LabelFormatPDF,
	}
	if settings != nil {
		out.PackageType = settings.DefaultPackageType
		out.LabelFormat = settings.DefaultLabelFormat
		out.SignatureRequired = settings.DefaultSignatureRequired
		out.OnlyRecipient = settings.DefaultOnlyRecipient
		out.Insure = settings.InsureByDefault
	}
	if override != nil {
		if override.PackageType != nil {
			out.PackageType = *override.PackageType
		}
		if override.SignatureRequired != nil {
			out.SignatureRequired = *override.SignatureRequired
		}
		if override.OnlyRecipient != nil {
			out.OnlyRecipient = *override.OnlyRecipient
		}
		if override.InsureByDefault != nil {
			out.Insure = *override.InsureByDefault
		}
	}
	if label.PackageType != nil {
		out.PackageType = *label.PackageType
	}
	if label.LabelFormat != "" {
		out.LabelFormat = label.LabelFormat
	}
	if label.SignatureRequired != nil {
		out.SignatureRequired = *label.SignatureRequired
	}
	if label.OnlyRecipient != nil {
		out.OnlyRecipient = *label.OnlyRecipient
	}
	if label.Insure != nil {
		out.Insure = *label.Insure
	}
	// MyParcel requires only_recipient and signature whenever a shipment is
	// insured (see MyParcel's shipment-options docs) -- enforced here, not
	// left as tribal knowledge callers must remember.
	if out.Insure {
		out.SignatureRequired = true
		out.OnlyRecipient = true
	}
	return gateOptionsForPackageType(out)
}

// gateOptionsForPackageType zeroes SignatureRequired/OnlyRecipient/Insure
// for Mailbox package specifically -- confirmed by a real 422 (error 3705,
// "Verzendingsopties kunnen niet worden gebruikt met Brievenbuspakje") that
// it's an unregistered/administrative mail product on MyParcel's side and
// cannot carry them. Every other non-Package type (Digital stamp, Pallet,
// Small package, Envelope) is deliberately left unvalidated here rather than
// assumed to be the same product class -- that exact kind of unconfirmed
// carrier/product generalization was already wrong once for PostNL's
// package_type support; MyParcel's real API is the authority for these,
// surfaced as a normal 422 if it does reject them.
func gateOptionsForPackageType(out ResolvedOptions) ResolvedOptions {
	if out.PackageType == PackageTypeMailboxPackage {
		out.SignatureRequired = false
		out.OnlyRecipient = false
		out.Insure = false
	}
	return out
}
