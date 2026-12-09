package actions

//events:delegated CreateCustomerUseCase records customers.customer.created

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	appassistant "github.com/adirkuhn/commerceos/application/assistant"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	applookups "github.com/adirkuhn/commerceos/application/lookups"
	"github.com/adirkuhn/commerceos/domain/assistant"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/lookups"
)

// ErrCustomerExists: the details match a customer the shop already has.
// The message names it, so the model uses it instead of a duplicate.
var ErrCustomerExists = errors.New("customer already exists")

type customerLister interface {
	Execute(ctx context.Context) ([]customersDomain.Customer, error)
}

type customerCreator interface {
	Execute(ctx context.Context, in appcustomers.CreateCustomerInput) (*customersDomain.Customer, error)
}

// customerChecker is the shop's VIES and KVK lookups; each runs only when
// the shop switched it on.
type customerChecker interface {
	Availability(ctx context.Context) (applookups.Availability, error)
	CheckVAT(ctx context.Context, number string) (*applookups.VATCheckResult, error)
	KVKProfile(ctx context.Context, kvkNumber, establishment string) (*lookups.KVKProfile, error)
}

// CreateCustomerAction proposes a new customer from details the user
// pasted or typed; confirming creates it through the customers use case.
type CreateCustomerAction struct {
	list    customerLister
	create  customerCreator
	lookups customerChecker
}

// NewCreateCustomerAction: checker may be nil (no lookups at all).
func NewCreateCustomerAction(list customerLister, create customerCreator, checker customerChecker) *CreateCustomerAction {
	return &CreateCustomerAction{list: list, create: create, lookups: checker}
}

var _ appassistant.ProposalAction = (*CreateCustomerAction)(nil)

func (a *CreateCustomerAction) Kind() assistant.ProposalKind { return assistant.KindCreateCustomer }

func (a *CreateCustomerAction) Tool() assistant.ToolDefinition {
	address := object(map[string]any{
		"line1":    str("Street and house number."),
		"line2":    str("Second address line, if any."),
		"postcode": str("Postcode."),
		"city":     str("City."),
		"country":  str("Two-letter country code, e.g. NL."),
	})
	return assistant.ToolDefinition{
		Name: "propose_customer",
		Description: "Propose a new customer for the user to confirm, from the details they gave (company or person name, " +
			"KVK number, VAT number, email, phone, address). Search first (search_customers) -- if they already exist, use " +
			"that customer instead. Nothing is saved until the user confirms; after this call, stop and tell them the " +
			"proposal is ready. Fill only what the user gave; never invent details.",
		Parameters: object(map[string]any{
			"type":         map[string]any{"type": "string", "enum": []string{"company", "private"}, "description": "company for a business, private for a person."},
			"company_name": str("The company's name (type company)."),
			"first_name":   str("The person's first name (or the contact person at a company)."),
			"last_name":    str("The person's last name."),
			"kvk_number":   str("Dutch Chamber of Commerce (KVK) number."),
			"vat_number":   str("VAT number (BTW-id), e.g. NL123456782B01."),
			"email":        str("Email address."),
			"phone":        str("Phone number as given."),
			"language": map[string]any{"type": "string", "enum": customersDomain.DocumentLanguages,
				"description": "Language for their invoices and quotes, only when clear (e.g. they wrote in Dutch)."},
			"address": address,
		}, "type"),
	}
}

type customerArgs struct {
	Type        string       `json:"type"`
	CompanyName string       `json:"company_name"`
	FirstName   string       `json:"first_name"`
	LastName    string       `json:"last_name"`
	KVKNumber   string       `json:"kvk_number"`
	VATNumber   string       `json:"vat_number"`
	Email       string       `json:"email"`
	Phone       string       `json:"phone"`
	Language    string       `json:"language"`
	Address     *addressArgs `json:"address"`
}

type addressArgs struct {
	Line1    string `json:"line1"`
	Line2    string `json:"line2"`
	Postcode string `json:"postcode"`
	City     string `json:"city"`
	Country  string `json:"country"`
}

// customerPayload is the customer as it will be created, normalised.
type customerPayload struct {
	Type        string      `json:"type"`
	CompanyName string      `json:"company_name"`
	FirstName   string      `json:"first_name"`
	LastName    string      `json:"last_name"`
	KVKNumber   string      `json:"kvk_number"`
	VATNumber   string      `json:"vat_number"`
	Email       string      `json:"email"`
	Phone       string      `json:"phone"`
	Language    string      `json:"language"`
	Address     addressArgs `json:"address"`
}

type customerProposalPreview struct {
	customerPayload
	Name     string    `json:"name"`
	VATCheck *vatCheck `json:"vat_check"`
	KVKCheck *kvkCheck `json:"kvk_check"`
}

type vatCheck struct {
	Valid bool   `json:"valid"`
	Name  string `json:"name"`
	Error string `json:"error"`
}

type kvkCheck struct {
	Found bool   `json:"found"`
	Name  string `json:"name"`
	Error string `json:"error"`
}

func (a *CreateCustomerAction) Prepare(ctx context.Context, args json.RawMessage) (json.RawMessage, json.RawMessage, error) {
	var in customerArgs
	if err := decode(args, &in); err != nil {
		return nil, nil, err
	}
	p := normaliseCustomer(in)
	if err := customerOf(p.input()).Validate(); err != nil {
		return nil, nil, fmt.Errorf("the customer isn't valid: %w", err)
	}
	if err := a.checkDuplicate(ctx, p); err != nil {
		return nil, nil, err
	}
	preview := customerProposalPreview{customerPayload: p, Name: customerOf(p.input()).DisplayName()}
	a.check(ctx, p, &preview)

	payloadJSON, err := encode(p)
	if err != nil {
		return nil, nil, err
	}
	previewJSON, err := encode(preview)
	if err != nil {
		return nil, nil, err
	}
	return payloadJSON, previewJSON, nil
}

// check runs the shop's VIES and KVK lookups that are switched on; a
// failed lookup is shown on the proposal, it doesn't stop it.
func (a *CreateCustomerAction) check(ctx context.Context, p customerPayload, preview *customerProposalPreview) {
	if a.lookups == nil || (p.VATNumber == "" && p.KVKNumber == "") {
		return
	}
	avail, err := a.lookups.Availability(ctx)
	if err != nil {
		return
	}
	if avail.VIES && p.VATNumber != "" {
		c, err := a.lookups.CheckVAT(ctx, p.VATNumber)
		switch {
		case err != nil:
			preview.VATCheck = &vatCheck{Error: err.Error()}
		case c != nil:
			preview.VATCheck = &vatCheck{Valid: c.Valid, Name: c.Name}
		}
	}
	if avail.KVK && p.KVKNumber != "" {
		prof, err := a.lookups.KVKProfile(ctx, p.KVKNumber, "")
		switch {
		case errors.Is(err, lookups.ErrKVKNotFound):
			preview.KVKCheck = &kvkCheck{}
		case err != nil:
			preview.KVKCheck = &kvkCheck{Error: err.Error()}
		case prof != nil:
			preview.KVKCheck = &kvkCheck{Found: true, Name: prof.Name}
		}
	}
}

// checkDuplicate refuses details that match a customer already there by
// KVK number, VAT number or email.
func (a *CreateCustomerAction) checkDuplicate(ctx context.Context, p customerPayload) error {
	all, err := a.list.Execute(ctx)
	if err != nil {
		return fmt.Errorf("check existing customers: %w", err)
	}
	for _, c := range all {
		var same string
		switch {
		case p.KVKNumber != "" && digits(c.KVKNumber) == p.KVKNumber:
			same = "KVK number"
		case p.VATNumber != "" && vatKey(c.VATNumber) == p.VATNumber:
			same = "VAT number"
		case p.Email != "" && strings.EqualFold(strings.TrimSpace(c.Email), p.Email):
			same = "email"
		default:
			continue
		}
		return fmt.Errorf("%w: %s (id %s) has the same %s -- use customer_id %s instead of proposing a new customer",
			ErrCustomerExists, c.DisplayName(), c.ID, same, c.ID)
	}
	return nil
}

func normaliseCustomer(in customerArgs) customerPayload {
	p := customerPayload{
		Type:        strings.TrimSpace(in.Type),
		CompanyName: strings.TrimSpace(in.CompanyName),
		FirstName:   strings.TrimSpace(in.FirstName),
		LastName:    strings.TrimSpace(in.LastName),
		KVKNumber:   digits(in.KVKNumber),
		VATNumber:   vatKey(in.VATNumber),
		Email:       strings.ToLower(strings.TrimSpace(in.Email)),
		Phone:       strings.TrimSpace(in.Phone),
	}
	if slices.Contains(customersDomain.DocumentLanguages, in.Language) {
		p.Language = in.Language
	}
	if in.Address != nil {
		p.Address = addressArgs{
			Line1: strings.TrimSpace(in.Address.Line1), Line2: strings.TrimSpace(in.Address.Line2),
			Postcode: strings.TrimSpace(in.Address.Postcode), City: strings.TrimSpace(in.Address.City),
			Country: strings.ToUpper(strings.TrimSpace(in.Address.Country)),
		}
	}
	return p
}

func (p customerPayload) input() appcustomers.CreateCustomerInput {
	return appcustomers.CreateCustomerInput{
		Type: customersDomain.Type(p.Type), CompanyName: p.CompanyName, KVKNumber: p.KVKNumber, VATNumber: p.VATNumber,
		Email: p.Email, FirstName: p.FirstName, LastName: p.LastName,
		Billing: customersDomain.Address{
			FirstName: p.FirstName, LastName: p.LastName, Company: p.CompanyName,
			Address1: p.Address.Line1, Address2: p.Address.Line2, Postcode: p.Address.Postcode, City: p.Address.City,
			Country: p.Address.Country, Email: p.Email, Phone: p.Phone,
		},
		ShipToBilling: true,
		Invoicing:     customersDomain.Invoicing{Language: p.Language},
	}
}

// customerOf is the customer the input would create, to check and name it.
func customerOf(in appcustomers.CreateCustomerInput) customersDomain.Customer {
	return customersDomain.Customer{
		Type: in.Type, CompanyName: in.CompanyName, KVKNumber: in.KVKNumber, VATNumber: in.VATNumber,
		Email: in.Email, FirstName: in.FirstName, LastName: in.LastName, Billing: in.Billing, Invoicing: in.Invoicing,
	}
}

func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, s)
}

// vatKey is a VAT number without spaces or dots, upper case.
func vatKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToUpper(r)
		}
		return -1
	}, s)
}

func (a *CreateCustomerAction) Execute(ctx context.Context, payload json.RawMessage, _ appassistant.ConfirmChoices) (appassistant.ActionResult, error) {
	var p customerPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return appassistant.ActionResult{}, fmt.Errorf("createCustomerAction: decode payload: %w", err)
	}
	// Someone may have added them since it was proposed.
	if err := a.checkDuplicate(ctx, p); err != nil {
		return appassistant.ActionResult{}, err
	}
	c, err := a.create.Execute(ctx, p.input())
	if err != nil {
		return appassistant.ActionResult{}, fmt.Errorf("createCustomerAction: %w", err)
	}
	// The ref is the client number, never the name: it goes into events.
	return appassistant.ActionResult{ID: c.ID, Ref: c.ClientNumber}, nil
}
