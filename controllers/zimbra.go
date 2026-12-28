// Copyright 2026 The Casdoor Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package controllers

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/casdoor/casdoor/object"
)

type LockZimbraAccountRequest struct {
	UserId        string `json:"userId"`
	Locked        *bool  `json:"locked"`
	AdminUsername string `json:"adminUsername"`
	AdminPassword string `json:"adminPassword"`
}

type CreateZimbraAccountRequest struct {
	UserId        string `json:"userId"`
	Password      string `json:"password"`
	AdminUsername string `json:"adminUsername"`
	AdminPassword string `json:"adminPassword"`
}

func getZimbraLdapForUser(userId string) (*object.User, *object.Ldap, error) {
	user, err := object.GetUser(userId)
	if err != nil {
		return nil, nil, err
	}
	if user == nil {
		return nil, nil, fmt.Errorf("the user: %s does not exist", userId)
	}
	if strings.TrimSpace(user.Email) == "" || strings.TrimSpace(user.Ldap) == "" {
		return nil, nil, object.ErrZimbraInvalidInput
	}
	emailParts := strings.SplitN(strings.TrimSpace(user.Email), "@", 2)
	if len(emailParts) != 2 || emailParts[1] == "" {
		return nil, nil, object.ErrZimbraInvalidInput
	}
	domainParts := strings.Split(emailParts[1], ".")
	for i, part := range domainParts {
		if strings.TrimSpace(part) == "" {
			return nil, nil, object.ErrZimbraInvalidInput
		}
		domainParts[i] = "dc=" + strings.TrimSpace(part)
	}
	emailBaseDn := strings.Join(domainParts, ",")

	ldaps, err := object.GetLdaps(user.Owner)
	if err != nil {
		return nil, nil, err
	}
	for _, ldap := range ldaps {
		if ldap != nil && strings.EqualFold(strings.TrimSpace(ldap.BaseDn), emailBaseDn) {
			return user, ldap, nil
		}
	}
	return nil, nil, fmt.Errorf("no LDAP configuration for user email %s", user.Email)
}

func signInZimbraAdminIfProvided(ldapId string, username string, password string) error {
	if (username == "") != (password == "") {
		return object.ErrZimbraInvalidInput
	}
	if username == "" {
		return nil
	}
	return object.SignInZimbraAdmin(ldapId, username, password)
}

// LockZimbraAccount
// @Title LockZimbraAccount
// @Tag Account API
// @Description lock or activate the Zimbra account associated with a user in the built-in organization
// @Param body body controllers.LockZimbraAccountRequest true "The user, lock state, and optional Zimbra admin credentials"
// @Success 200 {object} controllers.Response The Response object
// @router /lock-zimbra-account [post]
func (c *ApiController) LockZimbraAccount() {
	if !c.RequireGlobalAdmin() {
		return
	}

	var request LockZimbraAccountRequest
	if err := json.Unmarshal(c.Ctx.Input.RequestBody, &request); err != nil {
		c.ResponseError(err.Error())
		return
	}
	if strings.TrimSpace(request.UserId) == "" || request.Locked == nil {
		c.ResponseError(c.T("general:Missing parameter"))
		return
	}
	request.UserId = strings.TrimSpace(request.UserId)

	user, ldap, err := getZimbraLdapForUser(request.UserId)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if err = signInZimbraAdminIfProvided(ldap.Id, request.AdminUsername, request.AdminPassword); err != nil {
		c.ResponseError(err.Error())
		return
	}

	status := "active"
	if *request.Locked {
		status = "locked"
	}
	if err = object.UpdateZimbraAccountStatus(ldap.Id, user.Email, status); err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.Data["json"] = WrapActionResponse(true)
	c.ServeJSON()
}

// CreateZimbraAccount
// @Title CreateZimbraAccount
// @Tag Account API
// @Description create a Zimbra account for a user in the built-in organization
// @Param body body controllers.CreateZimbraAccountRequest true "The user, Zimbra password, and optional Zimbra admin credentials"
// @Success 200 {object} controllers.Response The Response object
// @router /create-zimbra-account [post]
func (c *ApiController) CreateZimbraAccount() {
	if !c.RequireGlobalAdmin() {
		return
	}

	var request CreateZimbraAccountRequest
	if err := json.Unmarshal(c.Ctx.Input.RequestBody, &request); err != nil {
		c.ResponseError(err.Error())
		return
	}
	if strings.TrimSpace(request.UserId) == "" || request.Password == "" {
		c.ResponseError(c.T("general:Missing parameter"))
		return
	}
	request.UserId = strings.TrimSpace(request.UserId)

	_, ldap, err := getZimbraLdapForUser(request.UserId)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if err = signInZimbraAdminIfProvided(ldap.Id, request.AdminUsername, request.AdminPassword); err != nil {
		c.ResponseError(err.Error())
		return
	}

	zimbraId, err := object.CreateZimbraAccount(ldap.Id, request.UserId, request.Password)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk(zimbraId)
}
