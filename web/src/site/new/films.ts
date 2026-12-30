import type { PosterItem } from "../types";
import arcade from "./art/arcade.webp";
import canyon from "./art/canyon.webp";
import garden from "./art/garden.webp";
import map from "./art/map.webp";
import orbit from "./art/orbit.webp";
import road from "./art/road.webp";
import snow from "./art/snow.webp";
import sonar from "./art/sonar.webp";

// Made-up films with posters drawn for BadgARR: the new design shows packs on
// them until a Silo server sends its own titles.

const film = (id: string, title: string, year: number, image: string, release: string): PosterItem => ({
  id: "film-" + id, kind: "movie", title, year, image, fileName: `${title.replaceAll(" ", ".")}.${year}.${release}`,
});

export const FILMS: PosterItem[] = [
  film("canyon", "Red Canyon", 2019, canyon, "2160p.WEB-DL.DV.HDR10.DDP5.1.Atmos.H.265-GROUP"),
  film("orbit", "The Long Orbit", 2024, orbit, "2160p.UHD.BluRay.REMUX.DV.HDR10.HEVC.TrueHD.Atmos.7.1-GROUP"),
  film("sonar", "Deep Signal", 2023, sonar, "1080p.BluRay.x264.DTS-HD.MA.5.1-GROUP"),
  film("arcade", "Midnight Arcade", 2022, arcade, "2160p.UHD.BluRay.HDR10Plus.DTS-X.7.1.x265-GROUP"),
  film("snow", "Snowline", 2021, snow, "1080p.WEB-DL.DDP5.1.H.264-GROUP"),
  film("road", "Ember Road", 2020, road, "2160p.BluRay.REMUX.HDR10.HEVC.DTS-HD.MA.5.1-GROUP"),
  film("map", "The Cartographer", 2018, map, "1080p.BluRay.REMUX.AVC.TrueHD.7.1-GROUP"),
  film("garden", "Winter Garden", 2017, garden, "720p.WEB-DL.AAC2.0.H.264-GROUP"),
];
