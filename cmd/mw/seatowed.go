package main

import (
	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
)

// handoverOwed is mw postern owed as mw seat handover asks it, so that the seat
// is not handed over while a post of his is owed an answer (mw-gq6.1806). A
// host with no postern key has no post of his to answer: nil, and the handover
// is not asked.
func handoverOwed() (application.OwedReport, error) {
	keys, err := posternKeys()
	if err != nil {
		return nil, err
	}
	exists, err := keys.Exists()
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	governorKey, err := config.PosternGovernorKey()
	if err != nil {
		return nil, err
	}
	backend, err := posternBackend(keys)
	if err != nil {
		return nil, err
	}
	gateway, _, err := posternGateway()
	if err != nil {
		return nil, err
	}
	return application.PosternOwed{
		Postern: backend, Cipher: posternCipher(keys), Keys: keys, Notes: gateway,
		GovernorKey: governorKey, Now: posternClock,
	}, nil
}
