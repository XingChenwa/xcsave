package main

import (
	"errors"
	"regexp"
	"xcsave/modulehub"
)

var profileNumber = regexp.MustCompile("^[1-9][0-9]{0,18}$")

func (d *Desktop) CommunityProfile(id string) (modulehub.CommunityProfile, error) {
	var data modulehub.CommunityProfile
	if id != "me" && !profileNumber.MatchString(id) {
		return data, errors.New("无效的用户编号")
	}
	e := d.profileRequest("profiles/"+id, nil, &data)
	return data, e
}
func (d *Desktop) EditCommunityProfile(bio, accent string) error {
	return d.profileRequest("profiles/me", map[string]string{"bio": bio, "accent": accent}, nil)
}
func (d *Desktop) FollowAuthor(id string, value bool) error {
	if !profileNumber.MatchString(id) {
		return errors.New("无效的用户编号")
	}
	return d.profileRequest("profiles/"+id+"/follow", map[string]bool{"value": value}, nil)
}
func (d *Desktop) SaveExperience(id string, rating int) error {
	if !shareID.MatchString(id) {
		return errors.New("无效的存档编号")
	}
	return d.profileRequest("saves/"+id+"/experience", map[string]int{"rating": rating}, nil)
}
